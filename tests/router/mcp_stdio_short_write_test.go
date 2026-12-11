package router_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"brain/internal/mcp"
	"brain/internal/router"
)

type mcpShortReplyWriter struct{ writes int }

func (w *mcpShortReplyWriter) Write(p []byte) (int, error) {
	w.writes++
	return len(p) - 1, nil
}

func TestMCPStdioStopsAfterShortReplyWrite(t *testing.T) {
	d := &mcpArgumentDispatcher{}
	server := mcp.NewServer(d)
	const call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_delete","arguments":{"confirmed":true}}}`
	writer := &mcpShortReplyWriter{}
	err := server.ServeStdio(context.Background(), strings.NewReader(call+"\n"+call+"\n"), writer, router.ScopeProject, "alpha", router.Auth{})
	if !errors.Is(err, io.ErrShortWrite) || writer.writes != 1 || len(d.calls) != 1 {
		t.Fatalf("truncated reply did not stop dispatch: err=%v writes=%d calls=%d", err, writer.writes, len(d.calls))
	}
}
