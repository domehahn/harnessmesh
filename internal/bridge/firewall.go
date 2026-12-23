package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/domehahn/harnessmesh/internal/assurance"
	"github.com/domehahn/harnessmesh/internal/tenant"
)

// The action firewall decision endpoint (POST /api/v1/firewall/decisions)
// exposes assurance.EvaluateAction to an authenticated control plane - for
// example a capability broker that wants a second, independent deny before
// it lets an agent's proposed tool call run. It is decision-only: it
// evaluates the proposed action against the configured assurance policy and
// returns allow/deny with a reason and the rule that decided. It never
// executes the action, never creates an approval and never touches the
// collaboration engine or its store.
//
// Every failure answers with a deny body (decision "deny", allowed false),
// so a caller that only reads the body still fails closed.

const (
	firewallDecisionAllow    = "allow"
	firewallDecisionDeny     = "deny"
	firewallDecisionApproval = "require_approval"

	// Rule identifiers of denies that are not policy decisions.
	firewallRuleMalformed   = "request:malformed"
	firewallRuleTenant      = "request:tenant-mismatch"
	firewallRulePolicyError = "policy:unavailable"

	maxFirewallBody  = 1 << 20 // 1 MiB: a proposed action (a file write of a broker is at most 150k characters), not a payload store
	maxFirewallField = 4096
)

// firewallRequest is the proposed action. Identity fields (tenant, agent)
// are the caller's authoritative view of who is acting; the caller is an
// authenticated control plane, never the agent itself.
type firewallRequest struct {
	Tenant    string          `json:"tenant"`
	Project   string          `json:"project,omitempty"`
	SessionID string          `json:"session_id,omitempty"`
	Agent     string          `json:"agent"`
	Skill     string          `json:"skill,omitempty"`
	Tool      string          `json:"tool"`
	Operation string          `json:"operation"`
	Target    string          `json:"target,omitempty"`
	Path      string          `json:"path,omitempty"`
	Network   string          `json:"network,omitempty"`
	DataClass string          `json:"data_class,omitempty"`
	Args      json.RawMessage `json:"args,omitempty"`
}

type firewallResponse struct {
	Decision         string    `json:"decision"`
	Allowed          bool      `json:"allowed"`
	RequiresApproval bool      `json:"requires_approval"`
	Reason           string    `json:"reason,omitempty"`
	RuleID           string    `json:"rule_id,omitempty"`
	RiskScore        int       `json:"risk_score"`
	Findings         []string  `json:"findings,omitempty"`
	ActionDigest     string    `json:"action_digest,omitempty"`
	EvaluatedAt      time.Time `json:"evaluated_at"`
	// EvaluatedFor is the authenticated bridge caller that asked; Executed
	// is always false and documents that nothing was run.
	EvaluatedFor string `json:"evaluated_for"`
	Executed     bool   `json:"executed"`
}

func (s *Server) firewallDeny(w http.ResponseWriter, status int, ruleID, reason string) {
	writeJSON(w, status, firewallResponse{
		Decision: firewallDecisionDeny, Allowed: false, Reason: reason, RuleID: ruleID,
		EvaluatedAt: time.Now().UTC(), EvaluatedFor: s.cfg.Caller,
	})
}

func (s *Server) handleFirewallDecision(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		s.firewallDeny(w, http.StatusMethodNotAllowed, firewallRuleMalformed, "method not allowed")
		return
	}
	req, err := decodeFirewallRequest(r)
	if err != nil {
		s.firewallDeny(w, http.StatusBadRequest, firewallRuleMalformed, err.Error())
		return
	}
	// Tenant binding (E08-R037 model): a token that carries a tenant
	// identity may only ask about actions in that tenant.
	if identity, idErr := tenant.FromContext(r.Context()); idErr == nil && identity.Tenant != req.Tenant {
		s.firewallDeny(w, http.StatusForbidden, firewallRuleTenant, "tenant does not match the authenticated identity")
		return
	}
	policy := assurance.Policy{}
	if path := strings.TrimSpace(s.cfg.FirewallPolicyFile); path != "" {
		loaded, loadErr := assurance.LoadPolicy(path)
		if loadErr != nil {
			s.firewallDeny(w, http.StatusServiceUnavailable, firewallRulePolicyError, "firewall policy could not be loaded")
			return
		}
		policy = loaded
	}
	content := ""
	if len(req.Args) > 0 {
		var compact bytes.Buffer
		if err := json.Compact(&compact, req.Args); err != nil {
			s.firewallDeny(w, http.StatusBadRequest, firewallRuleMalformed, "invalid request body: args")
			return
		}
		content = compact.String()
	}
	action := assurance.Action{
		SessionID: req.SessionID, Tenant: req.Tenant, Project: req.Project, Agent: req.Agent, Skill: req.Skill,
		Tool: req.Tool, Operation: req.Operation, Target: req.Target, Path: req.Path, Network: req.Network,
		Content: content, DataClass: req.DataClass,
	}
	decision, evalErr := assurance.EvaluateAction(r.Context(), policy, action, nil)
	if evalErr != nil && decision.ActionDigest == "" {
		// Not a policy decision: the action could not be evaluated at all.
		s.firewallDeny(w, http.StatusBadRequest, firewallRuleMalformed, "action could not be evaluated")
		return
	}
	resp := firewallResponse{
		Decision: firewallDecisionAllow, Allowed: decision.Allowed, RequiresApproval: decision.RequiresApproval,
		Reason: decision.Reason, RuleID: decision.RuleID, RiskScore: decision.RiskScore, Findings: decision.Findings,
		ActionDigest: decision.ActionDigest, EvaluatedAt: decision.EvaluatedAt, EvaluatedFor: s.cfg.Caller,
	}
	if !decision.Allowed || evalErr != nil {
		resp.Allowed = false
		resp.Decision = firewallDecisionDeny
		if decision.RequiresApproval {
			resp.Decision = firewallDecisionApproval
		}
		if resp.Reason == "" {
			resp.Reason = "blocked by runtime policy"
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func decodeFirewallRequest(r *http.Request) (firewallRequest, error) {
	var req firewallRequest
	defer r.Body.Close()
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return req, errors.New("invalid request body: content type must be application/json")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxFirewallBody+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, errors.New("invalid request body: not a single JSON object with the declared fields")
	}
	if dec.More() {
		return req, errors.New("invalid request body: trailing data")
	}
	if _, err := dec.Token(); err != io.EOF {
		return req, errors.New("invalid request body: trailing data")
	}
	required := map[string]string{"tenant": req.Tenant, "agent": req.Agent, "tool": req.Tool, "operation": req.Operation}
	for _, name := range []string{"tenant", "agent", "tool", "operation"} {
		if strings.TrimSpace(required[name]) == "" {
			return req, fmt.Errorf("invalid request body: %s is required", name)
		}
	}
	fields := map[string]string{
		"tenant": req.Tenant, "project": req.Project, "session_id": req.SessionID, "agent": req.Agent, "skill": req.Skill,
		"tool": req.Tool, "operation": req.Operation, "target": req.Target, "path": req.Path, "network": req.Network,
		"data_class": req.DataClass,
	}
	for name, value := range fields {
		if len(value) > maxFirewallField {
			return req, fmt.Errorf("invalid request body: %s is too long", name)
		}
		if strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return req, fmt.Errorf("invalid request body: %s contains control characters", name)
		}
	}
	if len(req.Args) > 0 {
		trimmed := bytes.TrimSpace(req.Args)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return req, errors.New("invalid request body: args must be a JSON object")
		}
	}
	return req, nil
}
