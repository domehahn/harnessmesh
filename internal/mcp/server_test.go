package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/domehahn/harnessmesh/internal/agent"
	"github.com/domehahn/harnessmesh/internal/collaboration"
	"github.com/domehahn/harnessmesh/internal/config"
	"github.com/domehahn/harnessmesh/internal/contextpack"
	"github.com/domehahn/harnessmesh/internal/protocol"
	"github.com/domehahn/harnessmesh/internal/store"
	"github.com/domehahn/harnessmesh/internal/tenant"
)

func TestMCPServerHandshakeAndTools(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := &config.Config{
		Version: 2,
		Agents: map[string]config.AgentConfig{
			"claude": {Kind: "claude", Role: "executor", Writable: true},
			"codex":  {Kind: "codex", Role: "reviewer", Writable: false},
		},
	}
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      tmpDir,
		Projector: contextpack.New(tmpDir, cfg.Context),
		Harnesses: map[string]agent.Harness{},
	})

	ctx := context.Background()
	sess, err := eng.CreateSession(ctx, "hm_mcp", "MCP task")
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(eng, sess.ID, "claude")

	// 1. initialize
	initReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	resp, err := server.HandleMessage(ctx, initReq)
	if err != nil {
		t.Fatalf("initialize failed: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected initialize error: %+v", resp.Error)
	}

	// 2. tools/list
	listReq := []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	resp, err = server.HandleMessage(ctx, listReq)
	if err != nil {
		t.Fatalf("tools/list failed: %v", err)
	}
	resMap, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected tools/list result type: %T", resp.Result)
	}
	tools, ok := resMap["tools"].([]ToolDefinition)
	if !ok || len(tools) != 49 {
		t.Fatalf("expected 49 tools, got: %d", len(tools))
	}

	// 3. tools/call peer.list
	listCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 3,
		"method": "tools/call",
		"params": {
			"name": "peer.list",
			"arguments": {}
		}
	}`)
	resp, err = server.HandleMessage(ctx, listCall)
	if err != nil {
		t.Fatalf("tools/call peer.list failed: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("tool call error: %+v", resp.Error)
	}

	// 4. tools/call peer.submit_finding
	callReq := []byte(`{
		"jsonrpc": "2.0",
		"id": 4,
		"method": "tools/call",
		"params": {
			"name": "peer.submit_finding",
			"arguments": {
				"id": "HM-TEST-001",
				"severity": "medium",
				"category": "correctness",
				"claim": "Missing error check",
				"evidence": "main.go:42",
				"recommendation": "Check error"
			}
		}
	}`)
	resp, err = server.HandleMessage(ctx, callReq)
	if err != nil {
		t.Fatalf("tools/call submit_finding failed: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("tool call error: %+v", resp.Error)
	}

	// 5. tools/call peer.status
	statusReq := []byte(`{
		"jsonrpc": "2.0",
		"id": 5,
		"method": "tools/call",
		"params": {
			"name": "peer.status",
			"arguments": {}
		}
	}`)
	resp, err = server.HandleMessage(ctx, statusReq)
	if err != nil {
		t.Fatalf("tools/call peer.status failed: %v", err)
	}
	toolRes, ok := resp.Result.(ToolCallResult)
	if !ok || len(toolRes.Content) == 0 {
		t.Fatalf("unexpected tool call result: %+v", resp.Result)
	}
	var status protocol.StatusPayload
	if err := json.Unmarshal([]byte(toolRes.Content[0].Text), &status); err != nil {
		t.Fatalf("failed to unmarshal status payload: %v", err)
	}
	if status.OpenFindings != 1 {
		t.Fatalf("expected 1 open finding, got %d", status.OpenFindings)
	}
}

func TestMCPServer_StdioContract(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp_stdio.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := &config.Config{
		Version: 2,
		Agents: map[string]config.AgentConfig{
			"claude": {Kind: "claude", Role: "executor", Writable: true},
			"codex":  {Kind: "codex", Role: "reviewer", Writable: false},
		},
	}
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      tmpDir,
		Projector: contextpack.New(tmpDir, cfg.Context),
		Harnesses: map[string]agent.Harness{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sess, err := eng.CreateSession(ctx, "hm_mcp_stdio", "MCP stdio task")
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(eng, sess.ID, "claude")

	clientInReader, clientInWriter := io.Pipe()
	serverOutReader, serverOutWriter := io.Pipe()

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.ServeStdio(ctx, clientInReader, serverOutWriter)
	}()

	scanner := bufio.NewScanner(serverOutReader)

	// 1. Send initialize over pipe
	_, _ = clientInWriter.Write([]byte("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{}}\n"))
	if !scanner.Scan() {
		t.Fatalf("expected response for initialize: %v", scanner.Err())
	}
	var initResp JSONRPCResponse
	if err := json.Unmarshal(scanner.Bytes(), &initResp); err != nil {
		t.Fatalf("failed to parse init response: %v", err)
	}
	if initResp.Error != nil {
		t.Fatalf("initialize returned error: %+v", initResp.Error)
	}

	// 2. Send tools/list over pipe
	_, _ = clientInWriter.Write([]byte("{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/list\",\"params\":{}}\n"))
	if !scanner.Scan() {
		t.Fatalf("expected response for tools/list: %v", scanner.Err())
	}
	var listResp JSONRPCResponse
	if err := json.Unmarshal(scanner.Bytes(), &listResp); err != nil {
		t.Fatalf("failed to parse tools/list response: %v", err)
	}
	if listResp.Error != nil {
		t.Fatalf("tools/list returned error: %+v", listResp.Error)
	}
	resMap := listResp.Result.(map[string]any)
	toolsSlice := resMap["tools"].([]any)
	if len(toolsSlice) != 49 {
		t.Fatalf("expected 49 tools, got %d", len(toolsSlice))
	}

	// 3. Send peer.list over pipe
	_, _ = clientInWriter.Write([]byte("{\"jsonrpc\":\"2.0\",\"id\":3,\"method\":\"tools/call\",\"params\":{\"name\":\"peer.list\",\"arguments\":{}}}\n"))
	if !scanner.Scan() {
		t.Fatalf("expected response for peer.list: %v", scanner.Err())
	}
	var callResp JSONRPCResponse
	if err := json.Unmarshal(scanner.Bytes(), &callResp); err != nil {
		t.Fatalf("failed to parse peer.list response: %v", err)
	}
	if callResp.Error != nil {
		t.Fatalf("peer.list returned error: %+v", callResp.Error)
	}

	// Cleanly close writer and cancel context
	_ = clientInWriter.Close()
	cancel()
	_ = serverOutReader.Close()
}

type fakePeerHarness struct {
	response string
}

func (f *fakePeerHarness) ID() string          { return "codex" }
func (f *fakePeerHarness) AdapterType() string { return "codex" }
func (f *fakePeerHarness) Name() string        { return "codex" }
func (f *fakePeerHarness) Capabilities() config.AgentCapabilities {
	return config.AgentCapabilities{Review: true, AnswerQuestions: true}
}
func (f *fakePeerHarness) Health(ctx context.Context) error                         { return nil }
func (f *fakePeerHarness) Start(ctx context.Context, repo string) (string, error)   { return "", nil }
func (f *fakePeerHarness) Resume(ctx context.Context, sessionID, repo string) error { return nil }
func (f *fakePeerHarness) StartSession(ctx context.Context, repo string) (string, error) {
	return "codex-thread-mcp-123", nil
}
func (f *fakePeerHarness) ResumeSession(ctx context.Context, sessionID, repo string) error {
	return nil
}
func (f *fakePeerHarness) CloseSession(ctx context.Context, sessionID string) error {
	return nil
}
func (f *fakePeerHarness) Invoke(ctx context.Context, req agent.InvokeRequest) (agent.InvokeResult, error) {
	return agent.InvokeResult{
		AgentName: "codex",
		Text:      f.response,
		SessionID: "codex-thread-mcp-123",
	}, nil
}
func (f *fakePeerHarness) Run(ctx context.Context, req agent.Request) (protocol.AgentResult, error) {
	return protocol.AgentResult{
		AgentName: "codex",
		Text:      f.response,
	}, nil
}

func TestMCPServer_Converse(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp_converse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := &config.Config{
		Version: 2,
		Agents: map[string]config.AgentConfig{
			"antigravity": {Kind: "antigravity", Role: "executor", Writable: true},
			"codex":       {Kind: "codex", Role: "reviewer", Writable: false},
		},
	}
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      tmpDir,
		Projector: contextpack.New(tmpDir, cfg.Context),
		Harnesses: map[string]agent.Harness{
			"codex": &fakePeerHarness{response: "LGTM! The architecture looks solid."},
		},
	})

	ctx := context.Background()
	sess, err := eng.CreateSession(ctx, "hm_mcp_conv", "Converse task")
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(eng, sess.ID, "antigravity")

	callReq := []byte(`{
		"jsonrpc": "2.0",
		"id": 10,
		"method": "tools/call",
		"params": {
			"name": "peer.converse",
			"arguments": {
				"peer": "codex",
				"message": "Can you review this new module architecture?",
				"expected_outcome": "architecture_check"
			}
		}
	}`)
	resp, err := server.HandleMessage(ctx, callReq)
	if err != nil {
		t.Fatalf("HandleMessage failed: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	toolRes, ok := resp.Result.(ToolCallResult)
	if !ok || len(toolRes.Content) == 0 {
		t.Fatalf("unexpected result: %+v", resp.Result)
	}

	var convResp protocol.ConverseResponse
	if err := json.Unmarshal([]byte(toolRes.Content[0].Text), &convResp); err != nil {
		t.Fatalf("failed to unmarshal ConverseResponse: %v", err)
	}
	if convResp.Peer != "codex" {
		t.Errorf("expected peer codex, got %s", convResp.Peer)
	}
	if convResp.Type != "approval" {
		t.Errorf("expected type approval, got %s", convResp.Type)
	}
	if convResp.Response != "LGTM! The architecture looks solid." {
		t.Errorf("unexpected response text: %s", convResp.Response)
	}
}

func TestMCPServer_CollaborationTools(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "test_mcp_collab.db"))
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	spaceID := "space_mcp_test"

	participants := map[string]protocol.SpaceParticipant{
		"antigravity": {
			ID:       "antigravity",
			Adapter:  "antigravity",
			Mode:     protocol.ParticipantModeActive,
			Writable: true,
		},
		"codex": {
			ID:       "codex",
			Adapter:  "codex",
			Mode:     protocol.ParticipantModeOnDemand,
			Writable: false,
		},
	}

	cfg := &config.Config{
		Agents: map[string]config.AgentConfig{
			"antigravity": {Command: "echo", Writable: true},
			"codex":       {Command: "echo", Writable: false},
		},
	}

	harnesses := map[string]agent.Harness{
		"codex": &fakePeerHarness{response: "MCP analysis from codex."},
	}

	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      tmpDir,
		Harnesses: harnesses,
	})

	_, err = eng.SpaceService().CreateSpace(ctx, spaceID, tmpDir, "MCP Space", "MCP test", "antigravity", participants)
	if err != nil {
		t.Fatalf("CreateSpace failed: %v", err)
	}

	server := NewServer(eng, spaceID, "antigravity")

	// 1. collaboration.channels
	chCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 10,
		"method": "tools/call",
		"params": {
			"name": "collaboration.channels",
			"arguments": {
				"space_id": "space_mcp_test"
			}
		}
	}`)
	resp, err := server.HandleMessage(ctx, chCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("collaboration.channels failed: err=%v, respErr=%+v", err, resp.Error)
	}

	// 2. collaboration.publish
	pubCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 11,
		"method": "tools/call",
		"params": {
			"name": "collaboration.publish",
			"arguments": {
				"space_id": "space_mcp_test",
				"channel": "architecture",
				"message": "Let's review the MCP server tools",
				"mentions": ["codex"]
			}
		}
	}`)
	resp, err = server.HandleMessage(ctx, pubCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("collaboration.publish failed: err=%v, respErr=%+v", err, resp.Error)
	}

	// 3. collaboration.inbox
	inboxCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 12,
		"method": "tools/call",
		"params": {
			"name": "collaboration.inbox",
			"arguments": {
				"space_id": "space_mcp_test"
			}
		}
	}`)
	resp, err = server.HandleMessage(ctx, inboxCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("collaboration.inbox failed: err=%v, respErr=%+v", err, resp.Error)
	}

	// 4. collaboration.decide (propose)
	decCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 13,
		"method": "tools/call",
		"params": {
			"name": "collaboration.decide",
			"arguments": {
				"space_id": "space_mcp_test",
				"action": "propose",
				"title": "Use MCP collaboration tools",
				"statement": "Antigravity communicates with peers via collaboration.* MCP tools",
				"rationale": "Enables rich collaboration space coordination without human copying"
			}
		}
	}`)
	resp, err = server.HandleMessage(ctx, decCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("collaboration.decide failed: err=%v, respErr=%+v", err, resp.Error)
	}

	// 5. collaboration.status
	statusCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 14,
		"method": "tools/call",
		"params": {
			"name": "collaboration.status",
			"arguments": {
				"space_id": "space_mcp_test"
			}
		}
	}`)
	resp, err = server.HandleMessage(ctx, statusCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("collaboration.status failed: err=%v, respErr=%+v", err, resp.Error)
	}
}

func TestMCPServer_ChangeTools(t *testing.T) {
	ctx := context.Background()
	repoDir := t.TempDir()
	dbDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(dbDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = os.WriteFile(filepath.Join(repoDir, "hello.txt"), []byte("world\n"), 0644)

	cfg := &config.Config{
		ChangeControl: config.ChangeControlConfig{
			Enabled: true,
		},
	}
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config: cfg,
		Store:  st,
		Repo:   repoDir,
	})

	// The authenticated caller is the change author: change.create refuses
	// an "author" naming any other participant (see
	// TestMCPServer_ChangeCreateRejectsSpoofedAuthor), so the server is
	// bound to the same identity the request names.
	server := NewServer(eng, "", "antigravity")

	// 1. change.create
	createCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 20,
		"method": "tools/call",
		"params": {
			"name": "change.create",
			"arguments": {
				"title": "Add hello feature",
				"intent": "Demonstrate MeshCommit over MCP",
				"author": "antigravity"
			}
		}
	}`)
	resp, err := server.HandleMessage(ctx, createCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("change.create failed: err=%v, respErr=%+v", err, resp.Error)
	}

	callRes, ok := resp.Result.(ToolCallResult)
	if !ok || len(callRes.Content) == 0 {
		t.Fatalf("unexpected change.create result: %+v", resp.Result)
	}

	var createData struct {
		Change struct {
			ID       string `json:"id"`
			TreeHash string `json:"current_tree_hash"`
		} `json:"change"`
		Obligations []struct {
			ID string `json:"id"`
		} `json:"obligations"`
	}
	if err := json.Unmarshal([]byte(callRes.Content[0].Text), &createData); err != nil {
		t.Fatalf("failed to parse change.create response: %v", err)
	}

	changeID := createData.Change.ID
	if changeID == "" {
		t.Fatalf("expected non-empty change ID")
	}
	treeHash := createData.Change.TreeHash

	// 2. change.status
	statusCall := []byte(fmt.Sprintf(`{
		"jsonrpc": "2.0",
		"id": 21,
		"method": "tools/call",
		"params": {
			"name": "change.status",
			"arguments": {
				"change_id": "%s"
			}
		}
	}`, changeID))
	resp, err = server.HandleMessage(ctx, statusCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("change.status failed: err=%v, respErr=%+v", err, resp.Error)
	}

	// 3. change.diff
	diffCall := []byte(fmt.Sprintf(`{
		"jsonrpc": "2.0",
		"id": 22,
		"method": "tools/call",
		"params": {
			"name": "change.diff",
			"arguments": {
				"change_id": "%s"
			}
		}
	}`, changeID))
	resp, err = server.HandleMessage(ctx, diffCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("change.diff failed: err=%v, respErr=%+v", err, resp.Error)
	}

	// 4. change.evidence
	if len(createData.Obligations) > 0 {
		oblID := createData.Obligations[0].ID
		evidenceCall := []byte(fmt.Sprintf(`{
			"jsonrpc": "2.0",
			"id": 23,
			"method": "tools/call",
			"params": {
				"name": "change.evidence",
				"arguments": {
					"change_id": "%s",
					"obligation_id": "%s",
					"tree_hash": "%s",
					"evidence_type": "unit_tests",
					"result": "passed"
				}
			}
		}`, changeID, oblID, treeHash))
		resp, err = server.HandleMessage(ctx, evidenceCall)
		if err != nil || resp.Error != nil {
			t.Fatalf("change.evidence failed: err=%v, respErr=%+v", err, resp.Error)
		}
	}

	// 5. change.commit_status
	csCall := []byte(fmt.Sprintf(`{
		"jsonrpc": "2.0",
		"id": 24,
		"method": "tools/call",
		"params": {
			"name": "change.commit_status",
			"arguments": {
				"change_id": "%s"
			}
		}
	}`, changeID))
	resp, err = server.HandleMessage(ctx, csCall)
	if err != nil || resp.Error != nil {
		t.Fatalf("change.commit_status failed: err=%v, respErr=%+v", err, resp.Error)
	}
}

func TestMCPServer_EffectiveCallerFromContext(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := &config.Config{
		Version: 2,
		Agents: map[string]config.AgentConfig{
			"claude": {Kind: "claude", Role: "executor", Writable: true},
		},
	}
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      tmpDir,
		Projector: contextpack.New(tmpDir, cfg.Context),
		Harnesses: map[string]agent.Harness{},
	})

	server := NewServer(eng, "", "static-caller")

	// Context with an authenticated tenant identity
	authCtx := tenant.WithIdentity(context.Background(), tenant.Identity{
		Subject: "alice-subject",
		Tenant:  "tenant-alpha",
		Roles:   map[string]bool{"member": true},
	})

	if got := server.effectiveCaller(authCtx); got != "alice-subject" {
		t.Fatalf("expected effectiveCaller to be alice-subject, got %q", got)
	}
	if got := server.effectiveCaller(context.Background()); got != "static-caller" {
		t.Fatalf("expected effectiveCaller without context to fall back to static-caller, got %q", got)
	}

	// Try to spoof: send a request claiming From: static-caller when authenticated as alice-subject
	spoofCall := []byte(`{
		"jsonrpc": "2.0",
		"id": 99,
		"method": "tools/call",
		"params": {
			"name": "collaboration.publish",
			"arguments": {
				"from": "static-caller",
				"channel": "architecture",
				"message": "hello"
			}
		}
	}`)
	resp, err := server.HandleMessage(authCtx, spoofCall)
	if err != nil {
		t.Fatalf("HandleMessage returned err: %v", err)
	}
	toolRes, ok := resp.Result.(ToolCallResult)
	if !ok || !toolRes.IsError {
		t.Fatalf("expected tool error for caller spoofing, got: %+v", resp.Result)
	}
	if len(toolRes.Content) == 0 || !strings.Contains(toolRes.Content[0].Text, "cannot spoof sender identity") {
		t.Fatalf("unexpected error message: %+v", toolRes.Content)
	}
}

func TestMCPMemoryBlocksBrowserAuthorizeAndCognify(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp_deep.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := &config.Config{
		Version: 2,
		Agents: map[string]config.AgentConfig{
			"claude": {Kind: "claude", Role: "executor", Writable: true},
		},
		AgentPlatform: config.AgentPlatformConfig{
			Browser: config.BrowserConfig{
				Enabled:         true,
				Provider:        "stagehand",
				AllowedDomains:  []string{"docs.example.test"},
				RequireApproval: true,
			},
		},
	}
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      tmpDir,
		Projector: contextpack.New(tmpDir, cfg.Context),
		Harnesses: map[string]agent.Harness{},
	})
	defer eng.Close()

	ctx := context.Background()
	sess, err := eng.CreateSession(ctx, "hm_mcp_deep", "Deep MCP integration test")
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(eng, sess.ID, "claude")

	// 1. memory.block.put
	putReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"memory.block.put","arguments":{"project_id":"mesh","tier":"core","label":"arch_rule","value":"Inspect internal/mcp/server.go with @codex"}}}`)
	resp, err := server.HandleMessage(ctx, putReq)
	if err != nil || resp.Error != nil {
		t.Fatalf("memory.block.put failed: err=%v resp=%+v", err, resp)
	}
	if tr, ok := resp.Result.(ToolCallResult); !ok || tr.IsError {
		t.Fatalf("unexpected memory.block.put result: %+v", resp.Result)
	}

	// 2. memory.block.list
	listReq := []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory.block.list","arguments":{"project_id":"mesh","tier":"core"}}}`)
	resp, err = server.HandleMessage(ctx, listReq)
	if err != nil || resp.Error != nil {
		t.Fatalf("memory.block.list failed: err=%v resp=%+v", err, resp)
	}
	tr := resp.Result.(ToolCallResult)
	if tr.IsError || !strings.Contains(tr.Content[0].Text, "arch_rule") {
		t.Fatalf("unexpected memory.block.list output: %+v", tr)
	}

	// 3. knowledge.cognify
	cogReq := []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"knowledge.cognify","arguments":{"project_id":"mesh","focus_id":"file:internal/mcp/server.go","max_hops":1}}}`)
	resp, err = server.HandleMessage(ctx, cogReq)
	if err != nil || resp.Error != nil {
		t.Fatalf("knowledge.cognify failed: err=%v resp=%+v", err, resp)
	}
	tr = resp.Result.(ToolCallResult)
	if tr.IsError || !strings.Contains(tr.Content[0].Text, "AFFECTS_FILE") {
		t.Fatalf("unexpected knowledge.cognify output: %+v", tr)
	}

	// 4. browser.authorize
	brReq := []byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"browser.authorize","arguments":{"provider":"stagehand","kind":"extract","url":"https://docs.example.test/api","instruction":"extract endpoints","approved":true}}}`)
	resp, err = server.HandleMessage(ctx, brReq)
	if err != nil || resp.Error != nil {
		t.Fatalf("browser.authorize failed: err=%v resp=%+v", err, resp)
	}
	tr = resp.Result.(ToolCallResult)
	if tr.IsError || !strings.Contains(tr.Content[0].Text, "docs.example.test") || !strings.Contains(tr.Content[0].Text, "action_digest") {
		t.Fatalf("unexpected browser.authorize output: %+v", tr)
	}

	// 5. change.validate_spec
	specReq := []byte(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"change.validate_spec","arguments":{"title":"Add SDD gate","intent":"Enforce diff budget and never-cut list before commit","non_goals":["No UI redesign"],"scope":["internal/collaboration/meshcommit.go"],"max_changed_files":2,"max_changed_lines":120,"never_cut":[".github/workflows/**"],"verification_commands":["go test ./internal/collaboration/..."]}}}`)
	resp, err = server.HandleMessage(ctx, specReq)
	if err != nil || resp.Error != nil {
		t.Fatalf("change.validate_spec failed: err=%v resp=%+v", err, resp)
	}
	tr = resp.Result.(ToolCallResult)
	if tr.IsError || !strings.Contains(tr.Content[0].Text, "\"ready\": true") {
		t.Fatalf("unexpected change.validate_spec output: %+v", tr)
	}

	// 6. task.bead.upsert & task.bead.ready
	b1 := []byte(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"task.bead.upsert","arguments":{"project_id":"mesh","id":"bd-1","title":"Create schema","status":"done","priority":1}}}`)
	if resp, err = server.HandleMessage(ctx, b1); err != nil || resp.Error != nil {
		t.Fatalf("task.bead.upsert bd-1 failed: %v %+v", err, resp)
	}
	b2 := []byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"task.bead.upsert","arguments":{"project_id":"mesh","id":"bd-2","title":"Implement handler","status":"open","priority":1,"depends_on":["bd-1"]}}}`)
	if resp, err = server.HandleMessage(ctx, b2); err != nil || resp.Error != nil {
		t.Fatalf("task.bead.upsert bd-2 failed: %v %+v", err, resp)
	}
	readyReq := []byte(`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"task.bead.ready","arguments":{"project_id":"mesh"}}}`)
	resp, err = server.HandleMessage(ctx, readyReq)
	if err != nil || resp.Error != nil {
		t.Fatalf("task.bead.ready failed: %v %+v", err, resp)
	}
	tr = resp.Result.(ToolCallResult)
	if tr.IsError || !strings.Contains(tr.Content[0].Text, "bd-2") {
		t.Fatalf("expected bd-2 in task.bead.ready output, got %+v", tr)
	}
}
