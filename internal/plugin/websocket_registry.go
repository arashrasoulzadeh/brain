package plugin

import (
	"errors"
	"sync"
)

var ErrWebSocketConnectionStillTracked = errors.New("WebSocket connection still tracked")
var ErrWebSocketProjectRequired = errors.New("WebSocket project required")

type WebSocketConnection interface {
	Close() error
}

type WebSocketRegistry struct {
	mu          sync.Mutex
	connections map[string]webSocketConnectionEntry
}

type webSocketConnectionEntry struct {
	projectID     string
	principal     string
	sessionDigest string
	connection    WebSocketConnection
	watchKey      socketWatchKey
	wake          chan struct{}
}

// Only a trusted, admitted socket can register a watch. Notifications carry
// no data or credentials and coalesce until the reader obtains a new snapshot.
type socketWatchKey struct {
	project, plugin, version, resource string
}

func (r *WebSocketRegistry) watch(id string, key socketWatchKey) (<-chan struct{}, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.connections[id]
	if !ok || entry.projectID != key.project || entry.wake != nil {
		return nil, ErrActorDenied
	}
	entry.watchKey, entry.wake = key, make(chan struct{}, 1)
	r.connections[id] = entry
	return entry.wake, nil
}

func (r *WebSocketRegistry) notify(key socketWatchKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, entry := range r.connections {
		if entry.wake != nil && entry.watchKey == key {
			select {
			case entry.wake <- struct{}{}:
			default:
			}
		}
	}
}

func NewWebSocketRegistry() *WebSocketRegistry {
	return &WebSocketRegistry{connections: make(map[string]webSocketConnectionEntry)}
}

func (r *WebSocketRegistry) Register(id string, connection WebSocketConnection) {
	r.register(id, "", connection)
}

func (r *WebSocketRegistry) RegisterProject(id, projectID string, connection WebSocketConnection) error {
	if !isValidProjectID(projectID) {
		return ErrWebSocketProjectRequired
	}
	r.register(id, projectID, connection)
	return nil
}

func (r *WebSocketRegistry) register(id, projectID string, connection WebSocketConnection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.connections[id] = webSocketConnectionEntry{projectID: projectID, connection: connection}
}

func (r *WebSocketRegistry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.connections, id)
}

// BindPrincipal associates a verified principal and optional session digest
// with a tracked connection so session revocation or account suspension can
// close active sockets immediately without closing unrelated users.
func (r *WebSocketRegistry) BindPrincipal(id, principal, sessionDigest string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.connections[id]
	if !ok {
		return
	}
	entry.principal = principal
	entry.sessionDigest = sessionDigest
	r.connections[id] = entry
}

// CloseSession terminates all active WebSockets in projectID bound to sessionDigest.
func (r *WebSocketRegistry) CloseSession(projectID, sessionDigest string) error {
	if !isValidProjectID(projectID) || sessionDigest == "" {
		return ErrWebSocketProjectRequired
	}
	r.mu.Lock()
	var connections []WebSocketConnection
	for id, entry := range r.connections {
		if entry.projectID == projectID && entry.sessionDigest == sessionDigest {
			connections = append(connections, entry.connection)
			delete(r.connections, id)
		}
	}
	r.mu.Unlock()
	var closeError error
	for _, conn := range connections {
		if err := conn.Close(); err != nil && closeError == nil {
			closeError = err
		}
	}
	return closeError
}

// ClosePrincipal terminates all active WebSockets in projectID bound to principal.
func (r *WebSocketRegistry) ClosePrincipal(projectID, principal string) error {
	if !isValidProjectID(projectID) || principal == "" {
		return ErrWebSocketProjectRequired
	}
	r.mu.Lock()
	var connections []WebSocketConnection
	for id, entry := range r.connections {
		if entry.projectID == projectID && entry.principal == principal {
			connections = append(connections, entry.connection)
			delete(r.connections, id)
		}
	}
	r.mu.Unlock()
	var closeError error
	for _, conn := range connections {
		if err := conn.Close(); err != nil && closeError == nil {
			closeError = err
		}
	}
	return closeError
}

func (r *WebSocketRegistry) CloseAll() error {
	r.mu.Lock()
	connections := make([]WebSocketConnection, 0, len(r.connections))
	for _, entry := range r.connections {
		connections = append(connections, entry.connection)
	}
	r.connections = make(map[string]webSocketConnectionEntry)
	r.mu.Unlock()

	var closeError error
	for _, connection := range connections {
		if err := connection.Close(); err != nil && closeError == nil {
			closeError = err
		}
	}
	return closeError
}

func (r *WebSocketRegistry) CloseProject(projectID string) error {
	if !isValidProjectID(projectID) {
		return ErrWebSocketProjectRequired
	}
	r.mu.Lock()
	connections := make([]WebSocketConnection, 0)
	for id, entry := range r.connections {
		if entry.projectID == projectID {
			connections = append(connections, entry.connection)
			delete(r.connections, id)
		}
	}
	r.mu.Unlock()
	var closeError error
	for _, connection := range connections {
		if err := connection.Close(); err != nil && closeError == nil {
			closeError = err
		}
	}
	return closeError
}

func (r *WebSocketRegistry) Count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.connections)
}
