package mcp

import (
	"bufio"
	"bytes"
	"context"
	"io"

	"brain/internal/router"
)

const maxStdioLineBytes = 1 << 20

// ServeStdio runs the MCP JSON-RPC 2.0 loop over newline-delimited stdin/stdout
// (used by `brain mcp`). It exits cleanly on EOF or context cancellation.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer, scope router.Scope, projectID string, auth router.Auth) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), maxStdioLineBytes)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		out, hasReply := s.HandleJSONRPC(ctx, line, scope, projectID, auth)
		if !hasReply {
			continue
		}
		frame := append(out, '\n')
		if n, err := w.Write(frame); err != nil {
			return err
		} else if n != len(frame) {
			return io.ErrShortWrite
		}
	}
	return scanner.Err()
}
