package bridge

import (
	"container/ring"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/domehahn/harnessmesh/internal/protocol"
	"github.com/domehahn/harnessmesh/internal/tenant"
)

// BridgeProtocolVersion identifies the versioned WebSocket event envelope
// documented in docs/chatgpt-integration.md. Consumers should ignore
// envelopes with an unrecognized protocol string rather than failing.
const BridgeProtocolVersion = "harnessmesh.bridge/v1"

// Event is the documented WebSocket event envelope. It carries exactly one
// collaboration-plane event; HarnessMesh never puts model-generated
// reasoning or LLM output inside it, only transport state.
type Event struct {
	Protocol      string         `json:"protocol"`
	EventID       string         `json:"event_id"`
	Timestamp     time.Time      `json:"timestamp"`
	WorkspaceID   string         `json:"workspace_id,omitempty"`
	SessionID     string         `json:"session_id,omitempty"`
	Type          string         `json:"type"`
	Actor         string         `json:"actor,omitempty"`
	CorrelationID string         `json:"correlation_id,omitempty"`
	Payload       map[string]any `json:"payload,omitempty"`
}

const (
	wsSendQueueSize  = 64
	wsWriteWait      = 10 * time.Second
	wsPongWait       = 60 * time.Second
	wsPingInterval   = 30 * time.Second
	wsMaxMessageSize = 8 << 10 // clients only ever send pings/subscribe control frames
	replayBufferSize = 256
)

// hub fans out collaboration events to connected WebSocket clients. Each
// client has a small bounded send queue; a client that cannot keep up is
// disconnected rather than allowed to grow the queue without bound, so a
// slow or dead VS Code client can never exhaust server memory.
type hub struct {
	mu      sync.RWMutex
	clients map[*wsClient]struct{}

	replayMu  sync.Mutex
	replay    *ring.Ring
	replaySeq map[string]struct{} // recent event IDs, for dedup on rapid reconnects

	droppedSlowClients atomic.Uint64
	eventsBroadcast    atomic.Uint64
}

func newHub() *hub {
	return &hub{
		clients:   make(map[*wsClient]struct{}),
		replay:    ring.New(replayBufferSize),
		replaySeq: make(map[string]struct{}, replayBufferSize),
	}
}

type wsClient struct {
	conn      *websocket.Conn
	send      chan []byte
	spaceID   string // "" = all spaces the caller may see
	closeOnce sync.Once
	hub       *hub
	// authCtx carries the authenticated (tenant) identity of the request
	// that opened this connection, so every broadcast is re-authorized
	// against it. nil means no tenant identity (static bridge token).
	authCtx context.Context
}

// replayEntry is one encoded envelope in the replay ring, tagged with the
// space it belongs to so catch-up reads can be authorized per space.
type replayEntry struct {
	spaceID string
	raw     []byte
}

func (h *hub) register(c *wsClient) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *hub) unregister(c *wsClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	c.closeOnce.Do(func() { close(c.send) })
}

// broadcast fans an already-encoded event out to every client subscribed to
// its space (or to all spaces) for which allow (if non-nil) returns true.
// allow is evaluated outside the hub lock. A client whose send queue is full
// is disconnected immediately instead of blocking the broadcaster or growing
// unboundedly — this is the slow-consumer bound.
func (h *hub) broadcast(spaceID string, encoded []byte, allow func(*wsClient) bool) {
	h.eventsBroadcast.Add(1)
	h.mu.RLock()
	candidates := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		if c.spaceID != "" && spaceID != "" && c.spaceID != spaceID {
			continue
		}
		candidates = append(candidates, c)
	}
	h.mu.RUnlock()

	for _, c := range candidates {
		if allow != nil && !allow(c) {
			continue
		}
		h.deliver(c, encoded)
	}
}

// deliver performs a non-blocking send to c if it is still registered. The
// registration check and the send happen under the read lock so a
// concurrent unregister (which closes c.send) cannot race the send.
func (h *hub) deliver(c *wsClient, encoded []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if _, ok := h.clients[c]; !ok {
		return
	}
	select {
	case c.send <- encoded:
	default:
		h.droppedSlowClients.Add(1)
		go h.disconnectSlow(c)
	}
}

func (h *hub) disconnectSlow(c *wsClient) {
	h.unregister(c)
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

func (h *hub) recordForReplay(eventID, spaceID string, encoded []byte) {
	h.replayMu.Lock()
	defer h.replayMu.Unlock()
	h.replay.Value = replayEntry{spaceID: spaceID, raw: encoded}
	h.replay = h.replay.Next()
	h.replaySeq[eventID] = struct{}{}
	if len(h.replaySeq) > replayBufferSize*2 {
		// Cheap bound: rebuild from the ring rather than tracking eviction order.
		h.replaySeq = make(map[string]struct{}, replayBufferSize)
	}
}

// recentEvents returns up to replayBufferSize most-recently broadcast
// envelopes, oldest first, for GET /api/v1/events catch-up polling and for
// a freshly (re)connected WebSocket client that wants a short backfill.
// Callers must filter entries by space authorization before returning them.
func (h *hub) recentEvents() []replayEntry {
	h.replayMu.Lock()
	defer h.replayMu.Unlock()
	out := make([]replayEntry, 0, replayBufferSize)
	h.replay.Do(func(v any) {
		entry, ok := v.(replayEntry)
		if !ok {
			return
		}
		out = append(out, entry)
	})
	return out
}

// serveWebSocket upgrades the connection and pumps events for its lifetime.
// Origin is checked explicitly against this server's allowlist before the
// upgrade, never delegated to gorilla's default (which would allow any
// origin) and never permissive by default.
func (s *Server) serveWebSocket(w http.ResponseWriter, r *http.Request) {
	if !s.checkOrigin(r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	spaceID := r.URL.Query().Get("space_id")
	if spaceID != "" {
		if _, ok := s.authorizeSpace(w, r, spaceID); !ok {
			return
		}
	}
	authCtx := context.WithoutCancel(r.Context())

	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     func(*http.Request) bool { return true }, // already checked above
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(wsMaxMessageSize)

	c := &wsClient{
		conn:    conn,
		send:    make(chan []byte, wsSendQueueSize),
		spaceID: spaceID,
		hub:     s.hub,
		authCtx: authCtx,
	}
	s.hub.register(c)
	s.wsConnects.Add(1)

	// Best-effort short backfill so a client that just reconnected does not
	// have to re-derive state it may have missed while disconnected.
	backfillCache := map[string]bool{}
	for _, ev := range s.hub.recentEvents() {
		if spaceID != "" && ev.spaceID != spaceID {
			continue
		}
		if !s.spaceReadable(authCtx, ev.spaceID, backfillCache) {
			continue
		}
		select {
		case c.send <- ev.raw:
		default:
		}
	}

	go c.writePump()
	c.readPump(s)
}

func (c *wsClient) readPump(s *Server) {
	defer func() {
		c.hub.unregister(c)
		_ = c.conn.Close()
		s.wsDisconnects.Add(1)
	}()
	_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (c *wsClient) writePump() {
	ticker := time.NewTicker(wsPingInterval)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// bridgeEventListener converts collaboration.EventBus events into the
// documented bridge envelope and fans them to WebSocket clients. Registered
// once against the engine's existing EventBus — this file introduces no
// second, competing event system.
func (s *Server) bridgeEventListener(_ context.Context, evt *protocol.CollaborationEvent) {
	env := Event{
		Protocol:    BridgeProtocolVersion,
		EventID:     evt.ID,
		Timestamp:   evt.Timestamp,
		WorkspaceID: evt.SpaceID,
		Type:        evt.Type,
		Actor:       evt.Source,
		Payload:     evt.Payload,
	}
	if cid, ok := evt.Payload["correlation_id"].(string); ok {
		env.CorrelationID = cid
	}
	encoded, err := json.Marshal(env)
	if err != nil {
		return
	}
	s.hub.recordForReplay(evt.ID, evt.SpaceID, encoded)
	// Re-authorize every recipient against the event's space: the caller
	// must be a member, and the connection's tenant must own the space.
	// Decisions are memoized per tenant for this one broadcast.
	var cacheMu sync.Mutex
	perTenant := map[string]map[string]bool{}
	s.hub.broadcast(evt.SpaceID, encoded, func(c *wsClient) bool {
		ctx := c.authCtx
		if ctx == nil {
			ctx = context.Background()
		}
		key := ""
		if id, err := tenant.FromContext(ctx); err == nil {
			key = id.Tenant
		}
		cacheMu.Lock()
		defer cacheMu.Unlock()
		cache, ok := perTenant[key]
		if !ok {
			cache = map[string]bool{}
			perTenant[key] = cache
		}
		return s.spaceReadable(ctx, evt.SpaceID, cache)
	})
}

// checkOrigin enforces a strict, explicit allowlist. An empty allowlist
// means same-origin/non-browser clients only (no Origin header, e.g. the
// VS Code extension host's own WebSocket/HTTP client) - it never falls back
// to allowing everything.
func (s *Server) checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	for _, allowed := range s.allowedOrigins {
		if strings.EqualFold(allowed, origin) {
			return true
		}
	}
	return false
}

func fmtEventCounts(h *hub) string {
	return fmt.Sprintf("broadcast=%d dropped_slow_clients=%d", h.eventsBroadcast.Load(), h.droppedSlowClients.Load())
}
