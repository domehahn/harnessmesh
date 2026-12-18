package bridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/domehahn/harnessmesh/internal/collaboration"
	"github.com/domehahn/harnessmesh/internal/protocol"
)

// --- workspaces ---

func (s *Server) handleWorkspaces(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	spaces, err := s.engine.SpaceService().ListSpaces(r.Context())
	if err != nil {
		s.errors.Add(1)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// Only list spaces the authenticated caller is a member of (and, when
	// the token carries a tenant, that belong to that tenant).
	visible := make([]*protocol.CollaborationSpace, 0, len(spaces))
	for _, space := range spaces {
		if s.engine.CheckSpaceAccess(r.Context(), space, s.cfg.Caller) == nil {
			visible = append(visible, space)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": visible})
}

func (s *Server) handleWorkspaceByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces/")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	wantStatus := strings.HasSuffix(id, "/status")
	if wantStatus {
		id = strings.TrimSuffix(id, "/status")
	}
	space, ok := s.authorizeSpace(w, r, id)
	if !ok {
		return
	}
	if wantStatus {
		status, err := s.engine.SpaceStatus(r.Context(), id)
		if err != nil {
			s.errors.Add(1)
			writeError(w, statusForEngineError(err), err)
			return
		}
		writeJSON(w, http.StatusOK, status)
		return
	}
	writeJSON(w, http.StatusOK, space)
}

// --- inbox ---

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	spaceID := r.URL.Query().Get("space_id")
	// The inbox is bound to the authenticated identity. ?participant= is
	// accepted only for backward compatibility and only when it names that
	// same identity; any other value is refused, never honored.
	participant, err := s.resolveCaller(r.URL.Query().Get("participant"))
	if err != nil {
		s.denials.Add(1)
		writeError(w, http.StatusForbidden, err)
		return
	}
	if spaceID == "" {
		writeError(w, http.StatusBadRequest, errMissingParam("space_id"))
		return
	}
	if _, ok := s.authorizeSpace(w, r, spaceID); !ok {
		return
	}
	unreadOnly := r.URL.Query().Get("unread_only") == "true"
	inbox, err := s.engine.GetInbox(r.Context(), spaceID, participant, nil, unreadOnly)
	if err != nil {
		s.errors.Add(1)
		writeError(w, statusForEngineError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, inbox)
}

// --- messages ---

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.withIdempotency("POST /api/v1/messages", s.postMessage).ServeHTTP(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) postMessage(w http.ResponseWriter, r *http.Request) {
	var req protocol.PublishRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	from, err := s.resolveCaller(req.From)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	req.From = from
	if req.SpaceID == "" {
		writeError(w, http.StatusBadRequest, errMissingParam("space_id"))
		return
	}
	if _, ok := s.authorizeSpace(w, r, req.SpaceID); !ok {
		return
	}
	res, err := s.engine.Publish(r.Context(), &req)
	if err != nil {
		s.errors.Add(1)
		writeError(w, statusForEngineError(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// --- tasks (MeshCommit change transactions; see docs/chatgpt-integration.md
// for why "task" maps onto HarnessMesh's existing MeshChange model rather
// than a new, parallel task abstraction) ---

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listTasks(w, r)
	case http.MethodPost:
		s.withIdempotency("POST /api/v1/tasks", s.createTask).ServeHTTP(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	spaceID := r.URL.Query().Get("space_id")
	if spaceID != "" {
		if _, ok := s.authorizeSpace(w, r, spaceID); !ok {
			return
		}
	}
	status := protocol.MeshChangeStatus(r.URL.Query().Get("status"))
	changes, err := s.engine.ListMeshChanges(r.Context(), spaceID, status)
	if err != nil {
		s.errors.Add(1)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	visible := make([]*protocol.MeshChange, 0, len(changes))
	cache := map[string]bool{}
	for _, chg := range changes {
		if s.changeVisible(r.Context(), chg, cache) {
			visible = append(visible, chg)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": visible})
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	var req protocol.CreateChangeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	author, err := s.resolveCaller(req.AuthorParticipant)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	req.AuthorParticipant = author
	switch {
	case req.SpaceID != "":
		if _, ok := s.authorizeSpace(w, r, req.SpaceID); !ok {
			return
		}
		if req.SessionID != "" && !s.authorizeSession(w, r, req.SessionID) {
			return
		}
	case req.SessionID != "":
		if !s.authorizeSession(w, r, req.SessionID) {
			return
		}
	}
	chg, err := s.engine.CreateChange(r.Context(), &req)
	if err != nil {
		s.errors.Add(1)
		writeError(w, statusForEngineError(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, chg)
}

func (s *Server) handleTaskByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPatch {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	existing, err := s.engine.GetMeshChange(r.Context(), id)
	if err != nil || existing == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("task %q not found", id))
		return
	}
	if !s.changeVisible(r.Context(), existing, map[string]bool{}) {
		s.denials.Add(1)
		writeError(w, http.StatusForbidden, fmt.Errorf("participant %q may not access task %q", s.cfg.Caller, id))
		return
	}
	switch r.Method {
	case http.MethodGet:
		chg := existing
		paths, _ := s.engine.GetChangePaths(r.Context(), id)
		obls, _ := s.engine.GetProofObligations(r.Context(), id)
		writeJSON(w, http.StatusOK, map[string]any{"task": chg, "paths": paths, "obligations": obls})
	case http.MethodPatch:
		var body struct {
			Action string `json:"action"` // "prepare" | "abort"
			Reason string `json:"reason,omitempty"`
		}
		if err := decodeJSONBody(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		var chg *protocol.MeshChange
		var err error
		switch body.Action {
		case "prepare":
			chg, err = s.engine.PrepareChange(r.Context(), id, s.cfg.Caller)
		case "abort":
			chg, err = s.engine.AbortChange(r.Context(), id, s.cfg.Caller, body.Reason)
		default:
			writeError(w, http.StatusBadRequest, errUnsupportedAction(body.Action))
			return
		}
		if err != nil {
			s.errors.Add(1)
			writeError(w, statusForEngineError(err), err)
			return
		}
		writeJSON(w, http.StatusOK, chg)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// --- artifacts (session-scoped evidence) ---

func (s *Server) handleArtifacts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sessionID := r.URL.Query().Get("session_id")
		if sessionID == "" {
			writeError(w, http.StatusBadRequest, errMissingParam("session_id"))
			return
		}
		if !s.authorizeSession(w, r, sessionID) {
			return
		}
		ev, err := s.engine.Store().GetEvidence(r.Context(), sessionID)
		if err != nil {
			s.errors.Add(1)
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"artifacts": ev})
	case http.MethodPost:
		s.withIdempotency("POST /api/v1/artifacts", s.postArtifact).ServeHTTP(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) postArtifact(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		protocol.EvidencePayload
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.SessionID == "" {
		writeError(w, http.StatusBadRequest, errMissingParam("session_id"))
		return
	}
	source, err := s.resolveCaller(req.SourceAgent)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	if !s.authorizeSession(w, r, req.SessionID) {
		return
	}
	req.EvidencePayload.SourceAgent = source
	ev, err := s.engine.SubmitEvidence(r.Context(), req.SessionID, s.cfg.Caller, req.EvidencePayload)
	if err != nil {
		s.errors.Add(1)
		writeError(w, statusForEngineError(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

// --- findings / reviews ---

func (s *Server) handleFindings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sessionID := r.URL.Query().Get("session_id")
		if sessionID == "" {
			writeError(w, http.StatusBadRequest, errMissingParam("session_id"))
			return
		}
		if !s.authorizeSession(w, r, sessionID) {
			return
		}
		findings, err := s.engine.Store().GetFindings(r.Context(), sessionID)
		if err != nil {
			s.errors.Add(1)
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"findings": findings})
	case http.MethodPost:
		s.withIdempotency("POST /api/v1/findings", s.postFinding).ServeHTTP(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) postFinding(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		protocol.FindingPayload
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.SessionID == "" {
		writeError(w, http.StatusBadRequest, errMissingParam("session_id"))
		return
	}
	participant, err := s.resolveCaller(req.SourceParticipant)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	if req.SourceAgent != "" && req.SourceAgent != participant {
		writeError(w, http.StatusForbidden, errSpoof(req.SourceAgent, participant))
		return
	}
	if !s.authorizeSession(w, r, req.SessionID) {
		return
	}
	req.FindingPayload.SourceParticipant = participant
	req.FindingPayload.SourceAgent = participant
	if req.Timestamp.IsZero() {
		req.Timestamp = time.Now().UTC()
	}
	finding, err := s.engine.SubmitFinding(r.Context(), req.SessionID, s.cfg.Caller, req.FindingPayload)
	if err != nil {
		s.errors.Add(1)
		writeError(w, statusForEngineError(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, finding)
}

// --- events (polling fallback / reconnect catch-up) ---

func (s *Server) handleEventsPoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := queryInt(r, "limit", 100)
	// Only replay events from spaces the authenticated caller may read.
	cache := map[string]bool{}
	var events [][]byte
	for _, entry := range s.hub.recentEvents() {
		if s.spaceReadable(r.Context(), entry.spaceID, cache) {
			events = append(events, entry.raw)
		}
	}
	if len(events) > limit {
		events = events[len(events)-limit:]
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"events":[`))
	for i, raw := range events {
		if i > 0 {
			_, _ = w.Write([]byte(","))
		}
		_, _ = w.Write(raw)
	}
	_, _ = w.Write([]byte(`]}`))
}

// --- authorization helpers ---
//
// Every bridge request acts as exactly one participant: s.cfg.Caller, the
// identity this bridge instance's token is bound to. Request fields that
// name a participant are checked with resolveCaller (403 on mismatch);
// request fields that name a scope (space_id, session_id, task id) are
// checked here: the caller must be a member of the space/session, and the
// scope must belong to the token's tenant when the token carries one.

// accessStatus maps an authorization/lookup error to an HTTP status.
func accessStatus(err error) int {
	var spaceNotFound *protocol.SpaceNotFoundError
	var sessionNotFound *protocol.SessionNotFoundError
	switch {
	case errors.Is(err, collaboration.ErrSpaceAccessDenied):
		return http.StatusForbidden
	case errors.As(err, &spaceNotFound), errors.As(err, &sessionNotFound):
		return http.StatusNotFound
	}
	return statusForEngineError(err)
}

// authorizeSpace authorizes the bridge caller for spaceID, writing the error
// response itself when access is refused.
func (s *Server) authorizeSpace(w http.ResponseWriter, r *http.Request, spaceID string) (*protocol.CollaborationSpace, bool) {
	space, err := s.engine.AuthorizeSpaceAccess(r.Context(), spaceID, s.cfg.Caller)
	if err != nil {
		status := accessStatus(err)
		if status == http.StatusForbidden {
			s.denials.Add(1)
		}
		writeError(w, status, err)
		return nil, false
	}
	return space, true
}

// authorizeSession authorizes the bridge caller for a session-scoped
// resource (findings, artifacts), writing the error response itself when
// access is refused.
func (s *Server) authorizeSession(w http.ResponseWriter, r *http.Request, sessionID string) bool {
	if err := s.engine.AuthorizeSessionAccess(r.Context(), sessionID, s.cfg.Caller); err != nil {
		status := accessStatus(err)
		if status == http.StatusForbidden {
			s.denials.Add(1)
		}
		writeError(w, status, err)
		return false
	}
	return true
}

// spaceReadable reports whether the bridge caller may read events of
// spaceID under ctx's (tenant) identity. Events with no space are never
// replayed (fail closed). cache memoizes per request/broadcast.
func (s *Server) spaceReadable(ctx context.Context, spaceID string, cache map[string]bool) bool {
	if spaceID == "" || s.engine == nil {
		return false
	}
	if ok, hit := cache[spaceID]; hit {
		return ok
	}
	_, err := s.engine.AuthorizeSpaceAccess(ctx, spaceID, s.cfg.Caller)
	cache[spaceID] = err == nil
	return err == nil
}

// changeVisible reports whether the bridge caller may see a MeshCommit
// change: via its space if it has one, else via its session, else only if
// the caller authored it.
func (s *Server) changeVisible(ctx context.Context, chg *protocol.MeshChange, cache map[string]bool) bool {
	if chg == nil {
		return false
	}
	if chg.SpaceID != "" {
		return s.spaceReadable(ctx, chg.SpaceID, cache)
	}
	if chg.SessionID != "" {
		key := "session:" + chg.SessionID
		if ok, hit := cache[key]; hit {
			return ok
		}
		ok := s.engine.AuthorizeSessionAccess(ctx, chg.SessionID, s.cfg.Caller) == nil
		cache[key] = ok
		return ok
	}
	return chg.AuthorParticipant == s.cfg.Caller
}
