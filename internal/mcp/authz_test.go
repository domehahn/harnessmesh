package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/domehahn/harnessmesh/internal/collaboration"
	"github.com/domehahn/harnessmesh/internal/config"
	"github.com/domehahn/harnessmesh/internal/protocol"
	"github.com/domehahn/harnessmesh/internal/store"
	"github.com/domehahn/harnessmesh/internal/tenant"
)

const (
	mcpExec     = "claude-executor"
	mcpPeer     = "chatgpt-browser"
	mcpOutsider = "codex"

	mcpShared   = "space_mcp_shared"    // exec + peer
	mcpExecOnly = "space_mcp_exec_only" // exec only
	mcpOutOnly  = "space_mcp_codex"     // codex only
	mcpTenant   = "space_mcp_tenant_t1" // tenant t1, exec + peer
)

func setupMCPAuthzEnv(t *testing.T) *collaboration.Engine {
	t.Helper()
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp_authz.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := &config.Config{Version: 2, Agents: map[string]config.AgentConfig{
		mcpExec:     {Role: "executor", ExecutionMode: protocol.ExecutionModeManaged, Writable: true},
		mcpPeer:     {Role: "peer", ExecutionMode: protocol.ExecutionModeExternal},
		mcpOutsider: {Role: "reviewer", ExecutionMode: protocol.ExecutionModeExternal},
	}}
	eng := collaboration.NewEngine(collaboration.EngineConfig{Config: cfg, Store: st, Repo: tmpDir})
	t.Cleanup(eng.Close)

	ctx := context.Background()
	p := func(id string) protocol.SpaceParticipant {
		return protocol.SpaceParticipant{ID: id, Mode: protocol.ParticipantModePassive, Writable: id == mcpExec}
	}
	mk := func(ctx context.Context, id, writer string, members ...string) {
		t.Helper()
		ps := map[string]protocol.SpaceParticipant{}
		for _, m := range members {
			ps[m] = p(m)
		}
		if _, err := eng.SpaceService().CreateSpace(ctx, id, "proj-"+id, id, "", writer, ps); err != nil {
			t.Fatalf("CreateSpace %s: %v", id, err)
		}
	}
	mk(ctx, mcpShared, mcpExec, mcpExec, mcpPeer)
	mk(ctx, mcpExecOnly, mcpExec, mcpExec)
	mk(ctx, mcpOutOnly, "", mcpOutsider)
	mk(tenant.WithIdentity(ctx, tenant.Identity{Subject: "admin", Tenant: "t1"}), mcpTenant, mcpExec, mcpExec, mcpPeer)

	if err := eng.SpaceService().CreateChannel(ctx, &protocol.Channel{
		ID: "exec-private", SpaceID: mcpShared, Name: "exec-private",
		Visibility:          protocol.ChannelVisibilitySelectedParticipants,
		AllowedParticipants: []string{mcpExec},
		CreatedAt:           time.Now(),
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	for _, req := range []*protocol.PublishRequest{
		{SpaceID: mcpShared, ChannelID: "exec-private", From: mcpExec, Message: "exec-private-secret"},
		{SpaceID: mcpShared, ChannelID: "general", From: mcpExec, Message: "shared-hello", Mentions: []string{mcpPeer}},
		{SpaceID: mcpOutOnly, ChannelID: "general", From: mcpOutsider, Message: "codex-only-secret"},
	} {
		if _, err := eng.Publish(ctx, req); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}
	return eng
}

func callMCPTool(t *testing.T, ctx context.Context, s *Server, name string, args map[string]any) (string, bool) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	resp, err := s.HandleMessage(ctx, raw)
	if err != nil {
		return err.Error(), true
	}
	if resp.Error != nil {
		return resp.Error.Message, true
	}
	res, ok := resp.Result.(ToolCallResult)
	if !ok || len(res.Content) == 0 {
		t.Fatalf("unexpected result for %s: %+v", name, resp.Result)
	}
	return res.Content[0].Text, res.IsError
}

func TestMCP_SpaceScopedToolsRequireMembership(t *testing.T) {
	eng := setupMCPAuthzEnv(t)
	bg := context.Background()

	tests := []struct {
		name     string
		tool     string
		args     map[string]any
		wantErr  bool
		mustNot  string
		mustHave string
	}{
		{"inbox: non-member space", "collaboration.inbox", map[string]any{"space_id": mcpOutOnly}, true, "codex-only-secret", ""},
		{"inbox: untenanted caller on tenant space", "collaboration.inbox", map[string]any{"space_id": mcpTenant}, true, "", ""},
		{"inbox: unknown space", "collaboration.inbox", map[string]any{"space_id": "space_missing"}, true, "", ""},
		{"inbox: own, restricted channel hidden", "collaboration.inbox", map[string]any{"space_id": mcpShared}, false, "exec-private-secret", "shared-hello"},
		{"thread: non-member space", "collaboration.thread", map[string]any{"space_id": mcpOutOnly}, true, "codex-only-secret", ""},
		{"thread: restricted channel", "collaboration.thread", map[string]any{"space_id": mcpShared, "channel": "exec-private"}, true, "exec-private-secret", ""},
		{"thread: all channels filtered", "collaboration.thread", map[string]any{"space_id": mcpShared}, false, "exec-private-secret", "shared-hello"},
		{"channels: non-member space", "collaboration.channels", map[string]any{"space_id": mcpOutOnly}, true, "", ""},
		{"status: non-member space", "collaboration.status", map[string]any{"space_id": mcpOutOnly}, true, "", ""},
		{"publish: non-member space", "collaboration.publish", map[string]any{"space_id": mcpOutOnly, "message": "x"}, true, "", ""},
		{"reply: non-member space", "collaboration.reply", map[string]any{"space_id": mcpOutOnly, "message": "x"}, true, "", ""},
		{"subscribe: non-member space", "collaboration.subscribe", map[string]any{"space_id": mcpOutOnly}, true, "", ""},
		{"subscribe: as another participant", "collaboration.subscribe", map[string]any{"space_id": mcpShared, "participant_id": mcpExec}, true, "", ""},
		{"decide: non-member space", "collaboration.decide", map[string]any{"space_id": mcpOutOnly, "title": "t", "statement": "s"}, true, "", ""},
		{"positive: channels own space", "collaboration.channels", map[string]any{"space_id": mcpShared}, false, "", ""},
		{"positive: status own space", "collaboration.status", map[string]any{"space_id": mcpShared}, false, "", ""},
		{"positive: publish own space", "collaboration.publish", map[string]any{"space_id": mcpShared, "message": "peer-hello"}, false, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Fresh server per case: refusals count toward the per-tool
			// circuit breaker, which must not mask the next case.
			peer := NewServer(eng, "", mcpPeer)
			text, isErr := callMCPTool(t, bg, peer, tc.tool, tc.args)
			if isErr != tc.wantErr {
				t.Fatalf("isErr=%v, want %v: %s", isErr, tc.wantErr, text)
			}
			if tc.mustNot != "" && strings.Contains(text, tc.mustNot) {
				t.Fatalf("response leaked %q: %s", tc.mustNot, text)
			}
			if tc.mustHave != "" && !strings.Contains(text, tc.mustHave) {
				t.Fatalf("response missing %q: %s", tc.mustHave, text)
			}
		})
	}
}

func TestMCP_InboxTenantBoundary(t *testing.T) {
	eng := setupMCPAuthzEnv(t)
	tests := []struct {
		name    string
		ctx     context.Context
		space   string
		wantErr bool
	}{
		{"same tenant member", tenant.WithIdentity(context.Background(), tenant.Identity{Subject: mcpPeer, Tenant: "t1"}), mcpTenant, false},
		{"other tenant member", tenant.WithIdentity(context.Background(), tenant.Identity{Subject: mcpPeer, Tenant: "t2"}), mcpTenant, true},
		{"tenant caller on untenanted space", tenant.WithIdentity(context.Background(), tenant.Identity{Subject: mcpPeer, Tenant: "t1"}), mcpShared, true},
		{"same tenant non-member", tenant.WithIdentity(context.Background(), tenant.Identity{Subject: mcpOutsider, Tenant: "t1"}), mcpTenant, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := NewServer(eng, "", "unused-static-caller")
			text, isErr := callMCPTool(t, tc.ctx, srv, "collaboration.inbox", map[string]any{"space_id": tc.space})
			if isErr != tc.wantErr {
				t.Fatalf("isErr=%v, want %v: %s", isErr, tc.wantErr, text)
			}
		})
	}
}

func TestMCP_ChangeToolsBindAuthorAndSpace(t *testing.T) {
	eng := setupMCPAuthzEnv(t)
	bg := context.Background()
	chg, err := eng.CreateChange(bg, &protocol.CreateChangeRequest{SpaceID: mcpExecOnly, AuthorParticipant: mcpExec, Title: "exec-only change"})
	if err != nil {
		t.Fatalf("CreateChange: %v", err)
	}
	tests := []struct {
		name    string
		caller  string
		tool    string
		args    map[string]any
		wantErr bool
		errHas  string
	}{
		{"create: spoofed writer author", mcpPeer, "change.create", map[string]any{"title": "t", "author": mcpExec}, true, "cannot spoof"},
		{"create: in non-member space", mcpExec, "change.create", map[string]any{"title": "t", "space_id": mcpOutOnly}, true, "not a member"},
		{"status: non-member change", mcpPeer, "change.status", map[string]any{"change_id": chg.ID}, true, "not a member"},
		{"diff: non-member change", mcpPeer, "change.diff", map[string]any{"change_id": chg.ID}, true, "not a member"},
		{"abort: non-member change", mcpPeer, "change.abort", map[string]any{"change_id": chg.ID}, true, "not a member"},
		{"evidence: non-member change", mcpPeer, "change.evidence", map[string]any{"change_id": chg.ID, "evidence_type": "test_result", "result": "passed"}, true, "not a member"},
		{"positive: status own change", mcpExec, "change.status", map[string]any{"change_id": chg.ID}, false, ""},
		{"positive: create with own author", mcpExec, "change.create", map[string]any{"title": "t2", "author": mcpExec, "space_id": mcpExecOnly}, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, isErr := callMCPTool(t, bg, NewServer(eng, "", tc.caller), tc.tool, tc.args)
			if isErr != tc.wantErr {
				t.Fatalf("isErr=%v, want %v: %s", isErr, tc.wantErr, text)
			}
			if tc.errHas != "" && !strings.Contains(text, tc.errHas) {
				t.Fatalf("expected error containing %q, got: %s", tc.errHas, text)
			}
		})
	}
}
