package collaboration

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/domehahn/harnessmesh/internal/config"
	"github.com/domehahn/harnessmesh/internal/protocol"
	"github.com/domehahn/harnessmesh/internal/store"
	"github.com/domehahn/harnessmesh/internal/tenant"
)

func setupAccessEngine(t *testing.T) (*Engine, store.Store) {
	t.Helper()
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "access.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := &config.Config{Agents: map[string]config.AgentConfig{
		"writer":   {Writable: true},
		"reviewer": {Mode: "read-only"},
		"other":    {Mode: "read-only"},
	}}
	eng := NewEngine(EngineConfig{Config: cfg, Store: st, Repo: tmpDir})
	t.Cleanup(eng.Close)

	ctx := context.Background()
	member := func(id string, writable bool) protocol.SpaceParticipant {
		return protocol.SpaceParticipant{ID: id, Mode: protocol.ParticipantModePassive, Writable: writable}
	}
	if _, err := eng.SpaceService().CreateSpace(ctx, "sp_open", "proj-a", "open", "", "writer", map[string]protocol.SpaceParticipant{
		"writer": member("writer", true), "reviewer": member("reviewer", false), "other": member("other", false),
	}); err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	if _, err := eng.SpaceService().CreateSpace(ctx, "sp_writer_only", "proj-b", "writer only", "", "writer", map[string]protocol.SpaceParticipant{
		"writer": member("writer", true),
	}); err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	tctx := tenant.WithIdentity(ctx, tenant.Identity{Subject: "admin", Tenant: "t1"})
	if _, err := eng.SpaceService().CreateSpace(tctx, "sp_t1", "proj-t", "tenant t1", "", "writer", map[string]protocol.SpaceParticipant{
		"writer": member("writer", true), "reviewer": member("reviewer", false),
	}); err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	if err := st.SaveSession(ctx, &store.Session{ID: "sess_reviewer", Status: "active", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		Participants: map[string]store.ParticipantInfo{"reviewer": {AgentName: "reviewer"}}}); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	if err := st.SaveSession(tctx, &store.Session{ID: "sess_t1", TenantID: "t1", Status: "active", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		Participants: map[string]store.ParticipantInfo{"reviewer": {AgentName: "reviewer"}}}); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	return eng, st
}

func TestAuthorizeSpaceAccess(t *testing.T) {
	eng, _ := setupAccessEngine(t)
	bg := context.Background()
	t1 := tenant.WithIdentity(bg, tenant.Identity{Subject: "u1", Tenant: "t1"})
	t2 := tenant.WithIdentity(bg, tenant.Identity{Subject: "u2", Tenant: "t2"})

	tests := []struct {
		name        string
		ctx         context.Context
		space       string
		participant string
		wantDenied  bool
		wantMissing bool
	}{
		{"member", bg, "sp_open", "reviewer", false, false},
		{"writer", bg, "sp_writer_only", "writer", false, false},
		{"non-member (cross-space/project)", bg, "sp_writer_only", "reviewer", true, false},
		{"unknown participant", bg, "sp_open", "intruder", true, false},
		{"empty participant", bg, "sp_open", "", true, false},
		{"tenant member", t1, "sp_t1", "reviewer", false, false},
		{"cross-tenant member", t2, "sp_t1", "reviewer", true, false},
		{"untenanted caller on tenant space", bg, "sp_t1", "reviewer", true, false},
		{"tenant caller on untenanted space", t1, "sp_open", "reviewer", true, false},
		{"tenant non-member", t1, "sp_t1", "other", true, false},
		{"missing space", bg, "sp_missing", "reviewer", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := eng.AuthorizeSpaceAccess(tc.ctx, tc.space, tc.participant)
			var notFound *protocol.SpaceNotFoundError
			switch {
			case tc.wantDenied:
				if !errors.Is(err, ErrSpaceAccessDenied) {
					t.Fatalf("expected ErrSpaceAccessDenied, got %v", err)
				}
			case tc.wantMissing:
				if !errors.As(err, &notFound) {
					t.Fatalf("expected SpaceNotFoundError, got %v", err)
				}
			default:
				if err != nil {
					t.Fatalf("expected access, got %v", err)
				}
			}
		})
	}
}

func TestAuthorizeSessionAccess(t *testing.T) {
	eng, _ := setupAccessEngine(t)
	bg := context.Background()
	t1 := tenant.WithIdentity(bg, tenant.Identity{Subject: "u1", Tenant: "t1"})
	t2 := tenant.WithIdentity(bg, tenant.Identity{Subject: "u2", Tenant: "t2"})

	tests := []struct {
		name        string
		ctx         context.Context
		session     string
		participant string
		wantErr     bool
		wantMissing bool
	}{
		{"session participant", bg, "sess_reviewer", "reviewer", false, false},
		{"non-participant", bg, "sess_reviewer", "writer", true, false},
		{"tenant session participant", t1, "sess_t1", "reviewer", false, false},
		{"cross-tenant session", t2, "sess_t1", "reviewer", true, false},
		{"untenanted caller on tenant session", bg, "sess_t1", "reviewer", true, false},
		{"space id used as session id: member", bg, "sp_open", "other", false, false},
		{"space id used as session id: non-member", bg, "sp_writer_only", "reviewer", true, false},
		// The store mirrors spaces into the sessions table without their
		// tenant; the space record must win so this cannot bypass tenancy.
		{"tenant space id via mirrored session row", bg, "sp_t1", "writer", true, false},
		{"unknown scope", bg, "nope", "reviewer", true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := eng.AuthorizeSessionAccess(tc.ctx, tc.session, tc.participant)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected access, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected refusal")
			}
			var notFound *protocol.SessionNotFoundError
			if tc.wantMissing != errors.As(err, &notFound) {
				t.Fatalf("missing=%v but err=%v", tc.wantMissing, err)
			}
			if !tc.wantMissing && !errors.Is(err, ErrSpaceAccessDenied) {
				t.Fatalf("expected ErrSpaceAccessDenied, got %v", err)
			}
		})
	}
}

func TestGetInboxHidesRestrictedChannels(t *testing.T) {
	eng, _ := setupAccessEngine(t)
	ctx := context.Background()
	if err := eng.SpaceService().CreateChannel(ctx, &protocol.Channel{
		ID: "private", SpaceID: "sp_open", Name: "private",
		Visibility:          protocol.ChannelVisibilitySelectedParticipants,
		AllowedParticipants: []string{"writer", "reviewer"},
		CreatedAt:           time.Now(),
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if _, err := eng.Publish(ctx, &protocol.PublishRequest{SpaceID: "sp_open", ChannelID: "private", From: "writer", Message: "private-note"}); err != nil {
		t.Fatalf("Publish private: %v", err)
	}
	if _, err := eng.Publish(ctx, &protocol.PublishRequest{SpaceID: "sp_open", ChannelID: "general", From: "writer", Message: "public-note"}); err != nil {
		t.Fatalf("Publish general: %v", err)
	}

	tests := []struct {
		participant string
		wantPrivate bool
	}{
		{"reviewer", true},
		{"other", false},
	}
	for _, tc := range tests {
		t.Run(tc.participant, func(t *testing.T) {
			inbox, err := eng.GetInbox(ctx, "sp_open", tc.participant, nil, false)
			if err != nil {
				t.Fatalf("GetInbox: %v", err)
			}
			var sawPrivate, sawPublic bool
			for _, it := range inbox.Items {
				sawPrivate = sawPrivate || strings.Contains(fmt.Sprint(it.Payload, it.Summary), "private-note")
				sawPublic = sawPublic || strings.Contains(fmt.Sprint(it.Payload, it.Summary), "public-note")
			}
			if sawPrivate != tc.wantPrivate || !sawPublic {
				t.Fatalf("participant %q: sawPrivate=%v sawPublic=%v", tc.participant, sawPrivate, sawPublic)
			}
		})
	}
}
