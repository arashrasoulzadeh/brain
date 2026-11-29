package synapse

import (
	"context"
	"encoding/json"

	"brain/internal/execution"
)

// BeginHostCall admits at most one outstanding call and sixteen total calls
// per live, accepted function lease. It never trusts a worker's project,
// principal, or requested credentials. The caller must execute asynchronously
// so the stream receiver remains available to process child results.
func (s *Session) BeginHostCall(lease Lease, callID uint64, operation string, input json.RawMessage) (context.Context, execution.HostCallFunc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.lookupLocked(lease)
	if p == nil || !p.accepted || p.cancelling || p.ctx.Err() != nil || p.hostBusy ||
		callID != p.hostCalls+1 || callID > execution.MaxHostCalls || !execution.ValidHostCall(operation, input) {
		return nil, nil, ErrProtocol
	}
	req := p.assignment.Request
	if !execution.FunctionHostCallAllowed(req, operation) {
		return nil, nil, ErrProtocol
	}
	handler := execution.HostHandler(p.ctx)
	if handler == nil {
		return nil, nil, ErrProtocol
	}
	callCtx, cancel := context.WithCancel(execution.WithParent(p.ctx, req))
	p.hostCalls, p.hostBusy, p.hostCancel = callID, true, cancel
	return callCtx, handler, nil
}

// FinishHostCall fences late responses against the original lease. A child
// whose parent has completed, cancelled, or disconnected cannot return data.
func (s *Session) FinishHostCall(lease Lease, callID uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.lookupLocked(lease)
	if p == nil || !p.hostBusy || p.hostCalls != callID {
		return false
	}
	p.hostBusy = false
	p.cancelHostCall()
	return !p.cancelling && p.ctx.Err() == nil
}

// cancelHostCall is called under the session lock before releasing a lease
// or completing a host call. Retained contexts cannot outlive that authority.
func (p *pending) cancelHostCall() {
	if p.hostCancel != nil {
		p.hostCancel()
		p.hostCancel = nil
	}
}
