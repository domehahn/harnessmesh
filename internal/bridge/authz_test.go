package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/domehahn/harnessmesh/internal/collaboration"
	"github.com/domehahn/harnessmesh/internal/config"
	"github.com/domehahn/harnessmesh/internal/contextpack"
	"github.com/domehahn/harnessmesh/internal/protocol"
	"github.com/domehahn/harnessmesh/internal/store"
	"github.com/domehahn/harnessmesh/internal/tenant"
)

// Identities used by the multi-bridge authorization fixture. Bridge A acts
// as callerA, bridge B as callerB; callerC is a third member used to post
// into a channel only B may read.
const (
	callerA = "claude-executor"
	callerB = "codex-reviewer"
	callerC = "gemini-reviewer"

	tokenA = "bridge-a-token"
	tokenB = "bridge-b-token"

	spaceShared  = "space_shared"   // A, B and C are members
	spaceAOnly   = "space_a_only"   // project/workspace "proj-a", only A
	spaceBOnly   = "space_b_only"   // project/workspace "proj-b", only B
	spaceTenantX = "space_tenant_x" // tenant "tenant-x", A and B are members

	sessAOnly = "sess_a_only" // only A participates
	sessBOnly = "sess_b_only" // only B participates
)

type authzFixture struct {
	eng      *collaboration.Engine
	st       store.Store
	bridgeA  *Server
	bridgeB  *Server
	srvA     *httptest.Server
	srvB     *httptest.Server
	tmpDir   string
	privChan string
}

func participant(id string, writable bool) protocol.SpaceParticipant {
	now := time.Now().UTC()
	return protocol.SpaceParticipant{ID: id, Mode: protocol.ParticipantModePassive, Writable: writable, Roles: []string{}, Capabilities: []string{}, JoinedAt: now, UpdatedAt: now}
}

// setupAuthzFixture builds ONE shared engine/store with two real bridge
// instances in front of it - bridge A bound to callerA, bridge B bound to
// callerB - each served by its own in-process httptest server.
func setupAuthzFixture(t *testing.T) *authzFixture {
	t.Helper()
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "authz.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := &config.Config{
		Version: 2,
		Agents: map[string]config.AgentConfig{
			callerA: {Role: "executor", ExecutionMode: "managed", Writable: true},
			callerB: {Role: "reviewer", ExecutionMode: "external", Mode: "read-only"},
			callerC: {Role: "reviewer", ExecutionMode: "external", Mode: "read-only"},
		},
	}
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      tmpDir,
		Projector: contextpack.New(tmpDir, cfg.Context),
	})
	t.Cleanup(eng.Close)

	ctx := context.Background()
	svc := eng.SpaceService()
	mk := func(ctx context.Context, id, workspace, writer string, members ...string) {
		t.Helper()
		ps := map[string]protocol.SpaceParticipant{}
		for _, m := range members {
			ps[m] = participant(m, m == callerA)
		}
		if _, err := svc.CreateSpace(ctx, id, workspace, id, "authz test", writer, ps); err != nil {
			t.Fatalf("CreateSpace %s: %v", id, err)
		}
	}
	mk(ctx, spaceShared, tmpDir, callerA, callerA, callerB, callerC)
	mk(ctx, spaceAOnly, "proj-a", callerA, callerA)
	mk(ctx, spaceBOnly, "proj-b", "", callerB)
	tenantCtx := tenant.WithIdentity(ctx, tenant.Identity{Subject: "admin", Tenant: "tenant-x"})
	mk(tenantCtx, spaceTenantX, "proj-x", callerA, callerA, callerB)

	privChan := "b-private"
	if err := svc.CreateChannel(ctx, &protocol.Channel{
		ID: privChan, SpaceID: spaceShared, Name: privChan,
		Visibility:          protocol.ChannelVisibilitySelectedParticipants,
		AllowedParticipants: []string{callerB, callerC},
		CreatedBy:           callerC, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	for _, sess := range []*store.Session{
		{ID: sessAOnly, Status: "active", WriterParticipant: callerA, Participants: map[string]store.ParticipantInfo{callerA: {AgentName: callerA, Writable: true}}},
		{ID: sessBOnly, Status: "active", Participants: map[string]store.ParticipantInfo{callerB: {AgentName: callerB}}},
	} {
		sess.CreatedAt, sess.UpdatedAt = time.Now().UTC(), time.Now().UTC()
		if err := st.SaveSession(ctx, sess); err != nil {
			t.Fatalf("SaveSession %s: %v", sess.ID, err)
		}
	}

	bridgeA := NewServer(eng, Config{Token: tokenA, Caller: callerA, WebSocketEnabled: true})
	bridgeB := NewServer(eng, Config{Token: tokenB, Caller: callerB, WebSocketEnabled: true})
	t.Cleanup(bridgeA.Close)
	t.Cleanup(bridgeB.Close)
	srvA := httptest.NewServer(bridgeA.Handler())
	srvB := httptest.NewServer(bridgeB.Handler())
	t.Cleanup(srvA.Close)
	t.Cleanup(srvB.Close)

	return &authzFixture{eng: eng, st: st, bridgeA: bridgeA, bridgeB: bridgeB, srvA: srvA, srvB: srvB, tmpDir: tmpDir, privChan: privChan}
}

func (f *authzFixture) publish(t *testing.T, space, channel, from, text string, mentions ...string) {
	t.Helper()
	if _, err := f.eng.Publish(context.Background(), &protocol.PublishRequest{
		SpaceID: space, ChannelID: channel, From: from, Message: text, Mentions: mentions,
	}); err != nil {
		t.Fatalf("Publish %s/%s as %s: %v", space, channel, from, err)
	}
}

// httpDo issues a real HTTP request against an httptest bridge server.
func httpDo(t *testing.T, srv *httptest.Server, method, path, token string, body any) (int, string) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = strings.NewReader(string(mustJSON(t, body)))
	}
	req, err := http.NewRequest(method, srv.URL+path, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func inboxPath(space string, extra url.Values) string {
	q := url.Values{"space_id": []string{space}}
	for k, v := range extra {
		q[k] = v
	}
	return "/api/v1/inbox?" + q.Encode()
}

// TestBridge_TwoBridgesInboxIsolation is the E08-R037 regression test: two
// real bridge instances, each bound to its own caller, in front of one
// shared engine/store. Each reads its own inbox; neither can read the
// other's, by forging ?participant= or otherwise.
func TestBridge_TwoBridgesInboxIsolation(t *testing.T) {
	f := setupAuthzFixture(t)
	f.publish(t, spaceShared, "general", callerA, "note-for-b-from-a", callerB)
	f.publish(t, spaceShared, "general", callerB, "note-for-a-from-b", callerA)
	f.publish(t, spaceShared, f.privChan, callerC, "b-private-secret", callerB)
	f.publish(t, spaceBOnly, "general", callerB, "b-only-space-secret")

	type bridgeCase struct {
		name      string
		srv       *httptest.Server
		token     string
		self      string
		other     string
		ownSees   string
		ownHidden []string
	}
	cases := []bridgeCase{
		{name: "bridge A", srv: f.srvA, token: tokenA, self: callerA, other: callerB, ownSees: "note-for-a-from-b", ownHidden: []string{"b-private-secret", "b-only-space-secret"}},
		{name: "bridge B", srv: f.srvB, token: tokenB, self: callerB, other: callerA, ownSees: "note-for-b-from-a"},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/reads own inbox", func(t *testing.T) {
			code, body := httpDo(t, tc.srv, http.MethodGet, inboxPath(spaceShared, nil), tc.token, nil)
			if code != http.StatusOK {
				t.Fatalf("expected 200 reading own inbox, got %d: %s", code, body)
			}
			var inbox protocol.AgentInbox
			if err := json.Unmarshal([]byte(body), &inbox); err != nil {
				t.Fatalf("decode inbox: %v", err)
			}
			if inbox.ParticipantID != tc.self {
				t.Fatalf("inbox bound to %q, want %q", inbox.ParticipantID, tc.self)
			}
			if !strings.Contains(body, tc.ownSees) {
				t.Fatalf("expected own inbox to contain %q: %s", tc.ownSees, body)
			}
			for _, hidden := range tc.ownHidden {
				if strings.Contains(body, hidden) {
					t.Fatalf("own inbox leaked %q: %s", hidden, body)
				}
			}
		})
		t.Run(tc.name+"/explicit own participant param still works", func(t *testing.T) {
			code, body := httpDo(t, tc.srv, http.MethodGet, inboxPath(spaceShared, url.Values{"participant": {tc.self}}), tc.token, nil)
			if code != http.StatusOK || !strings.Contains(body, tc.ownSees) {
				t.Fatalf("expected 200 with own participant param, got %d: %s", code, body)
			}
		})
		t.Run(tc.name+"/cannot read other bridge's inbox", func(t *testing.T) {
			code, body := httpDo(t, tc.srv, http.MethodGet, inboxPath(spaceShared, url.Values{"participant": {tc.other}}), tc.token, nil)
			if code != http.StatusForbidden {
				t.Fatalf("expected 403 reading %q's inbox as %q, got %d: %s", tc.other, tc.self, code, body)
			}
			if strings.Contains(body, "note-for") || strings.Contains(body, "secret") {
				t.Fatalf("forbidden response leaked inbox content: %s", body)
			}
		})
	}

	// Bridge B legitimately sees the B-only channel and B-only space.
	if code, body := httpDo(t, f.srvB, http.MethodGet, inboxPath(spaceShared, nil), tokenB, nil); code != http.StatusOK || !strings.Contains(body, "b-private-secret") {
		t.Fatalf("expected bridge B to see its private channel message, got %d: %s", code, body)
	}
	if code, body := httpDo(t, f.srvB, http.MethodGet, inboxPath(spaceBOnly, nil), tokenB, nil); code != http.StatusOK {
		t.Fatalf("expected bridge B to read its own space inbox, got %d: %s", code, body)
	}
	// ...and bridge A's token does not work against bridge B at all.
	if code, _ := httpDo(t, f.srvB, http.MethodGet, inboxPath(spaceShared, nil), tokenA, nil); code != http.StatusUnauthorized {
		t.Fatalf("expected bridge A's token to be rejected by bridge B, got %d", code)
	}
}

func TestBridge_InboxAuthorization(t *testing.T) {
	f := setupAuthzFixture(t)
	f.publish(t, spaceBOnly, "general", callerB, "b-only-space-secret")

	tests := []struct {
		name     string
		srv      *httptest.Server
		token    string
		path     string
		wantCode int
	}{
		{"forged participant param (other member)", f.srvA, tokenA, inboxPath(spaceShared, url.Values{"participant": {callerB}}), http.StatusForbidden},
		{"forged participant param (non-member)", f.srvA, tokenA, inboxPath(spaceShared, url.Values{"participant": {"nobody"}}), http.StatusForbidden},
		{"forged participant param on own-only space", f.srvB, tokenB, inboxPath(spaceAOnly, url.Values{"participant": {callerA}}), http.StatusForbidden},
		{"cross-space/project: A reads B-only space", f.srvA, tokenA, inboxPath(spaceBOnly, nil), http.StatusForbidden},
		{"cross-space/project: B reads A-only space", f.srvB, tokenB, inboxPath(spaceAOnly, nil), http.StatusForbidden},
		{"cross-tenant: untenanted token reads tenant space", f.srvA, tokenA, inboxPath(spaceTenantX, nil), http.StatusForbidden},
		{"unknown space", f.srvA, tokenA, inboxPath("space_missing", nil), http.StatusNotFound},
		{"missing space_id", f.srvA, tokenA, "/api/v1/inbox", http.StatusBadRequest},
		{"positive: A own space", f.srvA, tokenA, inboxPath(spaceAOnly, nil), http.StatusOK},
		{"positive: B own space", f.srvB, tokenB, inboxPath(spaceBOnly, nil), http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, body := httpDo(t, tc.srv, http.MethodGet, tc.path, tc.token, nil)
			if code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", code, tc.wantCode, body)
			}
			if code != http.StatusOK && strings.Contains(body, "secret") {
				t.Fatalf("refused response leaked content: %s", body)
			}
		})
	}
}

func TestBridge_WorkspaceAuthorization(t *testing.T) {
	f := setupAuthzFixture(t)

	code, body := httpDo(t, f.srvA, http.MethodGet, "/api/v1/workspaces", tokenA, nil)
	if code != http.StatusOK {
		t.Fatalf("list workspaces: %d %s", code, body)
	}
	var listed struct {
		Workspaces []protocol.CollaborationSpace `json:"workspaces"`
	}
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatalf("decode: %v", err)
	}
	got := map[string]bool{}
	for _, s := range listed.Workspaces {
		got[s.ID] = true
	}
	if !got[spaceShared] || !got[spaceAOnly] || got[spaceBOnly] || got[spaceTenantX] || len(got) != 2 {
		t.Fatalf("bridge A listed wrong workspaces: %v", got)
	}

	tests := []struct {
		name     string
		srv      *httptest.Server
		token    string
		path     string
		wantCode int
	}{
		{"A gets B-only space", f.srvA, tokenA, "/api/v1/workspaces/" + spaceBOnly, http.StatusForbidden},
		{"A gets B-only space status", f.srvA, tokenA, "/api/v1/workspaces/" + spaceBOnly + "/status", http.StatusForbidden},
		{"B gets A-only space", f.srvB, tokenB, "/api/v1/workspaces/" + spaceAOnly, http.StatusForbidden},
		{"A gets tenant space", f.srvA, tokenA, "/api/v1/workspaces/" + spaceTenantX, http.StatusForbidden},
		{"unknown space", f.srvA, tokenA, "/api/v1/workspaces/space_missing", http.StatusNotFound},
		{"positive: A gets own space", f.srvA, tokenA, "/api/v1/workspaces/" + spaceAOnly, http.StatusOK},
		{"positive: A gets shared space status", f.srvA, tokenA, "/api/v1/workspaces/" + spaceShared + "/status", http.StatusOK},
		{"positive: B gets own space", f.srvB, tokenB, "/api/v1/workspaces/" + spaceBOnly, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if code, body := httpDo(t, tc.srv, http.MethodGet, tc.path, tc.token, nil); code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", code, tc.wantCode, body)
			}
		})
	}
}

func TestBridge_MessageAuthorization(t *testing.T) {
	f := setupAuthzFixture(t)
	tests := []struct {
		name     string
		srv      *httptest.Server
		token    string
		body     map[string]any
		wantCode int
	}{
		{"post as another participant", f.srvA, tokenA, map[string]any{"space_id": spaceShared, "channel_id": "general", "message": "x", "from": callerB}, http.StatusForbidden},
		{"post into non-member space", f.srvA, tokenA, map[string]any{"space_id": spaceBOnly, "channel_id": "general", "message": "x"}, http.StatusForbidden},
		{"post into other-tenant space", f.srvB, tokenB, map[string]any{"space_id": spaceTenantX, "channel_id": "general", "message": "x"}, http.StatusForbidden},
		{"post into unknown space", f.srvA, tokenA, map[string]any{"space_id": "space_missing", "channel_id": "general", "message": "x"}, http.StatusNotFound},
		{"positive: A posts to shared", f.srvA, tokenA, map[string]any{"space_id": spaceShared, "channel_id": "general", "message": "hi"}, http.StatusCreated},
		{"positive: B posts to own space with own from", f.srvB, tokenB, map[string]any{"space_id": spaceBOnly, "channel_id": "general", "message": "hi", "from": callerB}, http.StatusCreated},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if code, body := httpDo(t, tc.srv, http.MethodPost, "/api/v1/messages", tc.token, tc.body); code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", code, tc.wantCode, body)
			}
		})
	}
}

func TestBridge_TaskAuthorization(t *testing.T) {
	f := setupAuthzFixture(t)

	code, body := httpDo(t, f.srvA, http.MethodPost, "/api/v1/tasks", tokenA, map[string]any{"space_id": spaceAOnly, "title": "a-only task"})
	if code != http.StatusCreated {
		t.Fatalf("A creating task in own space: %d %s", code, body)
	}
	var chg protocol.MeshChange
	if err := json.Unmarshal([]byte(body), &chg); err != nil {
		t.Fatalf("decode: %v", err)
	}

	tests := []struct {
		name     string
		srv      *httptest.Server
		token    string
		method   string
		path     string
		body     any
		wantCode int
	}{
		{"B reads A's task", f.srvB, tokenB, http.MethodGet, "/api/v1/tasks/" + chg.ID, nil, http.StatusForbidden},
		{"B aborts A's task", f.srvB, tokenB, http.MethodPatch, "/api/v1/tasks/" + chg.ID, map[string]any{"action": "abort"}, http.StatusForbidden},
		{"B lists A-only space tasks", f.srvB, tokenB, http.MethodGet, "/api/v1/tasks?space_id=" + spaceAOnly, nil, http.StatusForbidden},
		{"B creates task in A-only space", f.srvB, tokenB, http.MethodPost, "/api/v1/tasks", map[string]any{"space_id": spaceAOnly, "title": "t"}, http.StatusForbidden},
		{"A creates task in B-only session", f.srvA, tokenA, http.MethodPost, "/api/v1/tasks", map[string]any{"session_id": sessBOnly, "title": "t"}, http.StatusForbidden},
		{"A creates task as another author", f.srvA, tokenA, http.MethodPost, "/api/v1/tasks", map[string]any{"space_id": spaceAOnly, "title": "t", "author_participant": callerB}, http.StatusForbidden},
		{"unknown task", f.srvA, tokenA, http.MethodGet, "/api/v1/tasks/chg_missing", nil, http.StatusNotFound},
		{"positive: A reads own task", f.srvA, tokenA, http.MethodGet, "/api/v1/tasks/" + chg.ID, nil, http.StatusOK},
		{"positive: A lists own space tasks", f.srvA, tokenA, http.MethodGet, "/api/v1/tasks?space_id=" + spaceAOnly, nil, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if code, body := httpDo(t, tc.srv, tc.method, tc.path, tc.token, tc.body); code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", code, tc.wantCode, body)
			}
		})
	}

	// Unfiltered listing never includes tasks from spaces the caller cannot see.
	code, body = httpDo(t, f.srvB, http.MethodGet, "/api/v1/tasks", tokenB, nil)
	if code != http.StatusOK || strings.Contains(body, chg.ID) {
		t.Fatalf("bridge B's unfiltered task list leaked A's task: %d %s", code, body)
	}
	code, body = httpDo(t, f.srvA, http.MethodGet, "/api/v1/tasks", tokenA, nil)
	if code != http.StatusOK || !strings.Contains(body, chg.ID) {
		t.Fatalf("bridge A's task list should include its own task: %d %s", code, body)
	}
}

func TestBridge_SessionScopedAuthorization(t *testing.T) {
	f := setupAuthzFixture(t)

	finding := func(session, id string, extra map[string]any) map[string]any {
		m := map[string]any{"session_id": session, "id": id, "severity": "low", "category": "style", "claim": "c"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	tests := []struct {
		name     string
		srv      *httptest.Server
		token    string
		method   string
		path     string
		body     any
		wantCode int
	}{
		{"positive: A posts finding to own session", f.srvA, tokenA, http.MethodPost, "/api/v1/findings", finding(sessAOnly, "f_a", nil), http.StatusCreated},
		{"positive: A reads own session findings", f.srvA, tokenA, http.MethodGet, "/api/v1/findings?session_id=" + sessAOnly, nil, http.StatusOK},
		{"B reads A-only session findings", f.srvB, tokenB, http.MethodGet, "/api/v1/findings?session_id=" + sessAOnly, nil, http.StatusForbidden},
		{"B reads A-only session reviews", f.srvB, tokenB, http.MethodGet, "/api/v1/reviews?session_id=" + sessAOnly, nil, http.StatusForbidden},
		{"B posts finding into A-only session", f.srvB, tokenB, http.MethodPost, "/api/v1/findings", finding(sessAOnly, "f_b", nil), http.StatusForbidden},
		{"B forges source_participant", f.srvB, tokenB, http.MethodPost, "/api/v1/findings", finding(sessBOnly, "f_b2", map[string]any{"source_participant": callerA}), http.StatusForbidden},
		{"B forges source_agent", f.srvB, tokenB, http.MethodPost, "/api/v1/findings", finding(sessBOnly, "f_b3", map[string]any{"source_agent": callerA}), http.StatusForbidden},
		{"positive: B posts finding to own session", f.srvB, tokenB, http.MethodPost, "/api/v1/findings", finding(sessBOnly, "f_b4", nil), http.StatusCreated},
		{"positive: B uses own space id as session id", f.srvB, tokenB, http.MethodPost, "/api/v1/findings", finding(spaceBOnly, "f_b5", nil), http.StatusCreated},
		{"A uses B-only space id as session id", f.srvA, tokenA, http.MethodGet, "/api/v1/findings?session_id=" + spaceBOnly, nil, http.StatusForbidden},
		{"A uses tenant space id as session id (mirrored session row)", f.srvA, tokenA, http.MethodGet, "/api/v1/findings?session_id=" + spaceTenantX, nil, http.StatusForbidden},
		{"unknown session", f.srvA, tokenA, http.MethodGet, "/api/v1/findings?session_id=sess_missing", nil, http.StatusNotFound},
		{"B reads A-only session artifacts", f.srvB, tokenB, http.MethodGet, "/api/v1/artifacts?session_id=" + sessAOnly, nil, http.StatusForbidden},
		{"B posts artifact into A-only session", f.srvB, tokenB, http.MethodPost, "/api/v1/artifacts", map[string]any{"session_id": sessAOnly, "type": "test_result"}, http.StatusForbidden},
		{"B forges artifact source_agent", f.srvB, tokenB, http.MethodPost, "/api/v1/artifacts", map[string]any{"session_id": sessBOnly, "source_agent": callerA}, http.StatusForbidden},
		{"positive: B posts artifact to own session", f.srvB, tokenB, http.MethodPost, "/api/v1/artifacts", map[string]any{"session_id": sessBOnly, "type": "test_result"}, http.StatusCreated},
		{"positive: B reads own session artifacts", f.srvB, tokenB, http.MethodGet, "/api/v1/artifacts?session_id=" + sessBOnly, nil, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, body := httpDo(t, tc.srv, tc.method, tc.path, tc.token, tc.body)
			if code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", code, tc.wantCode, body)
			}
			if code == http.StatusForbidden && strings.Contains(body, "f_a") {
				t.Fatalf("refused response leaked finding content: %s", body)
			}
		})
	}
}

func TestBridge_EventsFilteredByAuthorization(t *testing.T) {
	f := setupAuthzFixture(t)
	f.publish(t, spaceBOnly, "general", callerB, "b-only-event")
	f.publish(t, spaceAOnly, "general", callerA, "a-only-event")

	decode := func(body string) map[string]bool {
		var out struct {
			Events []Event `json:"events"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("decode events: %v: %s", err, body)
		}
		spaces := map[string]bool{}
		for _, e := range out.Events {
			spaces[e.WorkspaceID] = true
		}
		return spaces
	}
	code, body := httpDo(t, f.srvA, http.MethodGet, "/api/v1/events", tokenA, nil)
	if code != http.StatusOK {
		t.Fatalf("A poll: %d %s", code, body)
	}
	if got := decode(body); got[spaceBOnly] || !got[spaceAOnly] {
		t.Fatalf("bridge A poll saw wrong spaces: %v", got)
	}
	code, body = httpDo(t, f.srvB, http.MethodGet, "/api/v1/events", tokenB, nil)
	if code != http.StatusOK {
		t.Fatalf("B poll: %d %s", code, body)
	}
	if got := decode(body); !got[spaceBOnly] || got[spaceAOnly] {
		t.Fatalf("bridge B poll saw wrong spaces: %v", got)
	}
}

func TestBridge_WebSocketAuthorization(t *testing.T) {
	f := setupAuthzFixture(t)
	wsURL := func(srv *httptest.Server, token, space string) string {
		u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/events/ws?token=" + token
		if space != "" {
			u += "&space_id=" + space
		}
		return u
	}

	for _, tc := range []struct {
		name  string
		url   string
		code  int
		allow bool
	}{
		{"A subscribes to B-only space", wsURL(f.srvA, tokenA, spaceBOnly), http.StatusForbidden, false},
		{"A subscribes to tenant space", wsURL(f.srvA, tokenA, spaceTenantX), http.StatusForbidden, false},
		{"positive: A subscribes to own space", wsURL(f.srvA, tokenA, spaceAOnly), http.StatusSwitchingProtocols, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, resp, err := websocket.DefaultDialer.Dial(tc.url, nil)
			if conn != nil {
				defer conn.Close()
			}
			if tc.allow {
				if err != nil {
					t.Fatalf("expected upgrade, got %v", err)
				}
				return
			}
			if err == nil || resp == nil || resp.StatusCode != tc.code {
				status := 0
				if resp != nil {
					status = resp.StatusCode
				}
				t.Fatalf("expected handshake refusal %d, got status=%d err=%v", tc.code, status, err)
			}
		})
	}

	// An unfiltered connection only ever receives events from spaces the
	// caller may read.
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(f.srvA, tokenA, ""), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(20 * time.Millisecond)
	f.publish(t, spaceBOnly, "general", callerB, "b-only-live")
	f.publish(t, spaceAOnly, "general", callerA, "a-only-live")

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("did not receive own-space event: %v", err)
		}
		var env Event
		if err := json.Unmarshal(msg, &env); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if env.WorkspaceID == spaceBOnly || env.WorkspaceID == spaceTenantX {
			t.Fatalf("bridge A websocket received event from unauthorized space %q", env.WorkspaceID)
		}
		if env.WorkspaceID == spaceAOnly && env.Type == protocol.EventMessageCreated {
			return
		}
	}
}

// TestBridge_TenantBoundOAuthTokens covers the tenant model: an OAuth token
// whose introspection carries a tenant only sees that tenant's spaces, even
// though the bridge caller is a member everywhere.
func TestBridge_TenantBoundOAuthTokens(t *testing.T) {
	f := setupAuthzFixture(t)
	introspect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.FormValue("token") {
		case "tok-tenant-x":
			_, _ = w.Write([]byte(`{"active":true,"sub":"user-x","tenant":"tenant-x"}`))
		case "tok-tenant-y":
			_, _ = w.Write([]byte(`{"active":true,"sub":"user-y","tenant":"tenant-y"}`))
		default:
			_, _ = w.Write([]byte(`{"active":false}`))
		}
	}))
	defer introspect.Close()

	oauthBridge := NewServer(f.eng, Config{Caller: callerA, OAuthIntrospectionURL: introspect.URL})
	defer oauthBridge.Close()
	srv := httptest.NewServer(oauthBridge.Handler())
	defer srv.Close()

	tests := []struct {
		name     string
		token    string
		path     string
		wantCode int
	}{
		{"positive: tenant-x reads tenant-x inbox", "tok-tenant-x", inboxPath(spaceTenantX, nil), http.StatusOK},
		{"tenant-y reads tenant-x inbox", "tok-tenant-y", inboxPath(spaceTenantX, nil), http.StatusForbidden},
		{"tenant-x reads untenanted space", "tok-tenant-x", inboxPath(spaceShared, nil), http.StatusForbidden},
		{"tenant-x forges participant", "tok-tenant-x", inboxPath(spaceTenantX, url.Values{"participant": {callerB}}), http.StatusForbidden},
		{"tenant-y gets tenant-x workspace", "tok-tenant-y", "/api/v1/workspaces/" + spaceTenantX, http.StatusForbidden},
		{"inactive token", "tok-bogus", inboxPath(spaceTenantX, nil), http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if code, body := httpDo(t, srv, http.MethodGet, tc.path, tc.token, nil); code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", code, tc.wantCode, body)
			}
		})
	}

	code, body := httpDo(t, srv, http.MethodGet, "/api/v1/workspaces", "tok-tenant-x", nil)
	if code != http.StatusOK || !strings.Contains(body, spaceTenantX) || strings.Contains(body, spaceShared) {
		t.Fatalf("tenant-x listing wrong: %d %s", code, body)
	}
	code, body = httpDo(t, srv, http.MethodGet, "/api/v1/workspaces", "tok-tenant-y", nil)
	if code != http.StatusOK || strings.Contains(body, spaceTenantX) {
		t.Fatalf("tenant-y listing leaked tenant-x space: %d %s", code, body)
	}
}

func TestBridge_AccessStatusMapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"access denied", &collaboration.SpaceAccessError{Participant: "p", SpaceID: "s", Reason: "r"}, http.StatusForbidden},
		{"wrapped access denied", errors.Join(errors.New("ctx"), collaboration.ErrSpaceAccessDenied), http.StatusForbidden},
		{"space not found", &protocol.SpaceNotFoundError{SpaceID: "s"}, http.StatusNotFound},
		{"session not found", &protocol.SessionNotFoundError{SessionID: "s"}, http.StatusNotFound},
		{"other", errors.New("boom"), http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := accessStatus(tc.err); got != tc.want {
				t.Fatalf("accessStatus = %d, want %d", got, tc.want)
			}
		})
	}
}
