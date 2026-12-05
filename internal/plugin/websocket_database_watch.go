package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"brain/internal/database"

	"github.com/coder/websocket"
)

const (
	databaseWatchSendQueueCapacity = 32
	databaseWatchHeartbeatTimeout  = 60 * time.Second
	databaseWatchMaxControlPerMin  = 30
)

func isDatabaseWatchSocketPath(path string) bool {
	return path == "/database/published/user/watch/open" || path == "/database/published/public/watch/open"
}

func (g *webSocketGateway) issueDatabaseWatch(w http.ResponseWriter, r *http.Request, projectID, origin, path, table, watchTicket, watchAfter string) {
	if table == "" || strings.HasPrefix(table, "_brain_") {
		http.Error(w, "invalid socket route", http.StatusBadRequest)
		return
	}
	if _, err := database.QuoteIdentifier(table); err != nil {
		http.Error(w, "invalid socket route", http.StatusBadRequest)
		return
	}
	if (watchTicket != "" && !watchTokenPattern.MatchString(watchTicket)) ||
		(watchAfter != "" && !watchTokenPattern.MatchString(watchAfter)) {
		http.Error(w, "invalid watch resume token", http.StatusBadRequest)
		return
	}
	isPublic := path == "/database/published/public/watch/open"
	token := socketBearer(r)
	actorID := "public"
	if isPublic {
		if token != "" {
			http.Error(w, "connection denied", http.StatusForbidden)
			return
		}
	} else {
		if token == "" {
			http.Error(w, "user session required", http.StatusUnauthorized)
			return
		}
		actor, err := g.registry.ResolveUserSessionContext(r.Context(), projectID, token)
		if err != nil {
			http.Error(w, "connection denied", http.StatusForbidden)
			return
		}
		actorID = actor.ID
	}
	match, found := g.registry.MatchHTTPRoute(projectID, http.MethodPost, path)
	if !found || match.PluginID != "database" || (isPublic && match.Auth != "public") || (!isPublic && match.Auth != "user") {
		http.Error(w, "connection denied", http.StatusForbidden)
		return
	}
	binding := webSocketTicketBinding{
		call: HostCall{
			ProjectID:  projectID,
			ActorID:    actorID,
			PluginID:   match.PluginID,
			Version:    match.Version,
			Operation:  match.Operation,
			Capability: match.Capability,
			Resource:   table,
		},
		session:     token,
		path:        path,
		origin:      origin,
		watchTicket: watchTicket,
		watchAfter:  watchAfter,
		isPublic:    isPublic,
	}
	if _, err := g.admitDatabaseWatch(r.Context(), binding); err != nil {
		http.Error(w, "connection denied", http.StatusForbidden)
		return
	}
	ticket, err := g.tickets.issue(binding, time.Now(), MaxWebSocketTicketLifetime)
	if err != nil {
		http.Error(w, "connection denied", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ticket":     ticket,
		"expires_in": int(MaxWebSocketTicketLifetime.Seconds()),
		"protocol":   socketProtocol,
	})
}

func (g *webSocketGateway) admitDatabaseWatch(ctx context.Context, binding webSocketTicketBinding) (HTTPRouteMatch, error) {
	r := g.registry
	call := binding.call
	principal := "public"
	sessionDigest := ""
	if !binding.isPublic {
		actor, err := r.ResolveUserSessionContext(ctx, call.ProjectID, binding.session)
		if err != nil || actor.ID != call.ActorID {
			return HTTPRouteMatch{}, ErrActorDenied
		}
		principal = "user:" + actor.ID
		sessionDigest = authTokenDigest(binding.session)
	}
	match, ok := r.MatchHTTPRoute(call.ProjectID, http.MethodPost, binding.path)
	if !ok || match.PluginID != "database" || match.Version != call.Version || match.Operation != call.Operation ||
		match.Capability != call.Capability {
		return HTTPRouteMatch{}, ErrActorDenied
	}
	payload, _ := json.Marshal(map[string]string{"table": call.Resource})
	req := WorkerRequest{
		Protocol:            r.HostAPI,
		ProjectID:           call.ProjectID,
		PluginID:            "database",
		Version:             call.Version,
		Operation:           call.Operation,
		Payload:             payload,
		httpRoute:           &match,
		accessPrincipal:     principal,
		userSessionDigest:   sessionDigest,
		requireAccessPolicy: true,
	}
	if err := r.authorizeInvocation(req, false); err != nil {
		return HTTPRouteMatch{}, err
	}
	return match, nil
}

type databaseWatchWireFrame struct {
	Type       string `json:"type"`
	Table      string `json:"table,omitempty"`
	Ticket     string `json:"ticket,omitempty"`
	Revision   string `json:"revision,omitempty"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
	Resnapshot bool   `json:"resnapshot,omitempty"`
	Closed     bool   `json:"closed,omitempty"`
}

type databaseWatchControlFrame struct {
	Type     string `json:"type"`
	Revision string `json:"revision,omitempty"`
}

func (g *webSocketGateway) invokeWatchOp(ctx context.Context, binding webSocketTicketBinding, action string, payload map[string]string) (databaseWatchResponse, error) {
	prefix := "/database/published/user/watch/"
	if binding.isPublic {
		prefix = "/database/published/public/watch/"
	}
	match, ok := g.registry.MatchHTTPRoute(binding.call.ProjectID, http.MethodPost, prefix+action)
	if !ok || match.PluginID != "database" || match.Version != binding.call.Version {
		return databaseWatchResponse{}, ErrActorDenied
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return databaseWatchResponse{}, ErrInvalidWorkerRequest
	}
	cred := binding.session
	if binding.isPublic {
		cred = ""
	}
	resp, err := g.registry.InvokeHTTPRouteContext(ctx, binding.call.ProjectID, match, encoded, cred)
	if err != nil {
		return databaseWatchResponse{}, err
	}
	if !resp.Success || resp.ErrorCode != "" {
		return databaseWatchResponse{}, ErrActorDenied
	}
	var out databaseWatchResponse
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return databaseWatchResponse{}, ErrInvalidWorkerRequest
	}
	return out, nil
}

// watchDatabase manages one realtime database watch over the shared WebSocket
// transport using durable watch handoff, subscribe-before-fetch ordering,
// bounded send queue, heartbeat, renewal, cancellation, and resnapshot recovery.
func (g *webSocketGateway) watchDatabase(ctx context.Context, conn *websocket.Conn, id string, binding webSocketTicketBinding) {
	call := binding.call
	// Subscribe to local wakeups BEFORE opening/resuming durable watch so no
	// invalidation between initial bind and initial fetch can be lost.
	wake, err := g.registry.webSockets.watch(id, socketWatchKey{call.ProjectID, "database", call.Version, call.Resource})
	if err != nil {
		return
	}

	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	writerCtx, cancelWriter := context.WithCancel(watchCtx)

	queue := NewWebSocketSendQueue(databaseWatchSendQueueCapacity)
	sendSignal := make(chan struct{}, 1)
	writerDone := make(chan struct{})
	enqueue := func(frame databaseWatchWireFrame) bool {
		raw, err := json.Marshal(frame)
		if err != nil {
			cancel()
			return false
		}
		if err := queue.Enqueue(raw); err != nil {
			// Slow consumer exceeded bounded outbound queue; disconnect cleanly.
			_ = conn.Close(websocket.StatusPolicyViolation, "slow consumer")
			cancel()
			return false
		}
		select {
		case sendSignal <- struct{}{}:
		default:
		}
		return true
	}

	go func() {
		defer close(writerDone)
		for {
			for {
				frame := queue.Dequeue()
				if frame == nil {
					break
				}
				writeCtx, done := context.WithTimeout(writerCtx, 5*time.Second)
				err := conn.Write(writeCtx, websocket.MessageText, frame)
				done()
				if err != nil {
					cancel()
					return
				}
			}
			select {
			case <-writerCtx.Done():
				return
			case <-sendSignal:
			}
		}
	}()
	writerStopped := false
	stopWriter := func() {
		if writerStopped {
			return
		}
		writerStopped = true
		cancelWriter()
		<-writerDone
	}
	defer func() {
		stopWriter()
		cancel()
	}()

	// Open or resume durable watch.
	var activeTicket, activeRevision string
	var activeExpires int64
	resnapshot := false
	if binding.watchTicket != "" {
		after := binding.watchAfter
		if after == "" {
			after = strings.Repeat("0", 32)
		}
		polled, pollErr := g.invokeWatchOp(watchCtx, binding, "poll", map[string]string{
			"table":  call.Resource,
			"ticket": binding.watchTicket,
			"after":  after,
		})
		if pollErr == nil {
			activeTicket = binding.watchTicket
			activeRevision = polled.Revision
			activeExpires = polled.ExpiresAt
		} else {
			resnapshot = true
		}
	}
	if activeTicket == "" {
		opened, openErr := g.invokeWatchOp(watchCtx, binding, "open", map[string]string{"table": call.Resource})
		if openErr != nil {
			_ = conn.Close(websocket.StatusPolicyViolation, "watch denied")
			return
		}
		activeTicket = opened.Ticket
		activeRevision = opened.Revision
		activeExpires = opened.ExpiresAt
	}

	// Emit initial binding BEFORE client performs its initial HTTP fetch.
	if !enqueue(databaseWatchWireFrame{
		Type:       "subscribed",
		Table:      call.Resource,
		Ticket:     activeTicket,
		Revision:   activeRevision,
		ExpiresAt:  activeExpires,
		Resnapshot: resnapshot,
	}) {
		return
	}

	// If resuming and changes already occurred since watchAfter, emit invalidation immediately.
	if !resnapshot && binding.watchAfter != "" && binding.watchAfter != activeRevision {
		if !enqueue(databaseWatchWireFrame{
			Type:      "invalidation",
			Table:     call.Resource,
			Ticket:    activeTicket,
			Revision:  activeRevision,
			ExpiresAt: activeExpires,
		}) {
			return
		}
	}

	var hbMu sync.Mutex
	heartbeat := NewHeartbeatTracker(databaseWatchHeartbeatTimeout)
	heartbeat.Touch(time.Now())
	controlCh := make(chan databaseWatchControlFrame, 8)
	readErrCh := make(chan error, 1)

	go func() {
		windowStart := time.Now()
		windowCount := 0
		for {
			kind, data, err := conn.Read(watchCtx)
			if err != nil {
				readErrCh <- err
				return
			}
			now := time.Now()
			if now.Sub(windowStart) >= time.Minute {
				windowStart = now
				windowCount = 0
			}
			windowCount++
			if kind != websocket.MessageText || ValidateWebSocketFrame(data, 4096) != nil || windowCount > databaseWatchMaxControlPerMin {
				_ = conn.Close(websocket.StatusPolicyViolation, "invalid control frame")
				readErrCh <- ErrInvalidWorkerRequest
				return
			}
			var ctrl databaseWatchControlFrame
			if json.Unmarshal(data, &ctrl) != nil {
				_ = conn.Close(websocket.StatusInvalidFramePayloadData, "invalid control frame")
				readErrCh <- ErrInvalidWorkerRequest
				return
			}
			hbMu.Lock()
			heartbeat.Touch(now)
			hbMu.Unlock()
			select {
			case controlCh <- ctrl:
			case <-watchCtx.Done():
				return
			}
		}
	}()

	closeDurableWatch := func() {
		if activeTicket == "" {
			return
		}
		closeCtx, done := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = g.invokeWatchOp(closeCtx, binding, "close", map[string]string{
			"table":  call.Resource,
			"ticket": activeTicket,
		})
		done()
		activeTicket = ""
	}

	tickInterval := g.watchTick
	if tickInterval <= 0 {
		tickInterval = 500 * time.Millisecond
	}
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	lastSent := activeRevision
	checkAndDeliver := func() bool {
		if _, err := g.admitDatabaseWatch(watchCtx, binding); err != nil {
			closeDurableWatch()
			_ = conn.Close(websocket.StatusPolicyViolation, "watch revoked")
			return false
		}
		polled, err := g.invokeWatchOp(watchCtx, binding, "poll", map[string]string{
			"table":  call.Resource,
			"ticket": activeTicket,
			"after":  lastSent,
		})
		if err != nil {
			// Watch expired or schema migrated. Re-open if still authorized and signal resnapshot.
			reopened, openErr := g.invokeWatchOp(watchCtx, binding, "open", map[string]string{"table": call.Resource})
			if openErr != nil {
				closeDurableWatch()
				_ = conn.Close(websocket.StatusPolicyViolation, "watch revoked")
				return false
			}
			activeTicket = reopened.Ticket
			activeRevision = reopened.Revision
			activeExpires = reopened.ExpiresAt
			lastSent = reopened.Revision
			return enqueue(databaseWatchWireFrame{
				Type:       "resnapshot",
				Table:      call.Resource,
				Ticket:     activeTicket,
				Revision:   activeRevision,
				ExpiresAt:  activeExpires,
				Resnapshot: true,
			})
		}
		activeExpires = polled.ExpiresAt
		if polled.Changed != nil && *polled.Changed && polled.Revision != lastSent {
			activeRevision = polled.Revision
			lastSent = polled.Revision
			return enqueue(databaseWatchWireFrame{
				Type:      "invalidation",
				Table:     call.Resource,
				Ticket:    activeTicket,
				Revision:  activeRevision,
				ExpiresAt: activeExpires,
			})
		}
		return true
	}

	for {
		select {
		case <-watchCtx.Done():
			return
		case <-readErrCh:
			return
		case ctrl := <-controlCh:
			switch ctrl.Type {
			case "ping":
				if !enqueue(databaseWatchWireFrame{Type: "pong"}) {
					return
				}
			case "ack":
				if !watchTokenPattern.MatchString(ctrl.Revision) {
					_ = conn.Close(websocket.StatusInvalidFramePayloadData, "invalid ack")
					return
				}
				if ctrl.Revision != activeRevision {
					if !enqueue(databaseWatchWireFrame{
						Type:      "invalidation",
						Table:     call.Resource,
						Ticket:    activeTicket,
						Revision:  activeRevision,
						ExpiresAt: activeExpires,
					}) {
						return
					}
				}
			case "renew":
				if _, err := g.admitDatabaseWatch(watchCtx, binding); err != nil {
					closeDurableWatch()
					_ = conn.Close(websocket.StatusPolicyViolation, "watch revoked")
					return
				}
				renewed, err := g.invokeWatchOp(watchCtx, binding, "renew", map[string]string{
					"table":  call.Resource,
					"ticket": activeTicket,
				})
				if err != nil {
					// If expired/drifted, attempt resnapshot reopen.
					if !checkAndDeliver() {
						return
					}
					continue
				}
				activeRevision = renewed.Revision
				activeExpires = renewed.ExpiresAt
				if !enqueue(databaseWatchWireFrame{
					Type:      "renewed",
					Table:     call.Resource,
					Ticket:    activeTicket,
					Revision:  activeRevision,
					ExpiresAt: activeExpires,
				}) {
					return
				}
			case "close", "unsubscribe":
				closeDurableWatch()
				stopWriter()
				if raw, err := json.Marshal(databaseWatchWireFrame{Type: "closed", Table: call.Resource, Closed: true}); err == nil {
					wCtx, done := context.WithTimeout(context.Background(), time.Second)
					_ = conn.Write(wCtx, websocket.MessageText, raw)
					done()
				}
				_ = conn.Close(websocket.StatusNormalClosure, "unsubscribed")
				return
			default:
				_ = conn.Close(websocket.StatusInvalidFramePayloadData, "unknown control frame")
				return
			}
		case <-wake:
			if !checkAndDeliver() {
				return
			}
		case <-ticker.C:
			hbMu.Lock()
			alive := heartbeat.Alive(time.Now())
			hbMu.Unlock()
			if !alive {
				closeDurableWatch()
				_ = conn.Close(websocket.StatusPolicyViolation, "heartbeat timeout")
				return
			}
			if !checkAndDeliver() {
				return
			}
		}
	}
}
