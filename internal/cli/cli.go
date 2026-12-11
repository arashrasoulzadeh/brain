package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"

	"brain/internal/mcp"
	"brain/internal/router"
)

// Runner is the CLI presentation layer backed by any router.Dispatcher
// (in-process *router.Router or remote *router.RemoteClient).
type Runner struct {
	Dispatcher router.Dispatcher
	HTTPClient *http.Client
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	Getenv     func(string) string
}

// ExitCode maps typed router errors to stable CLI exit codes.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	rErr, ok := router.AsError(err)
	if !ok {
		return 1
	}
	switch rErr.Status {
	case http.StatusBadRequest:
		return 2
	case http.StatusUnauthorized, http.StatusForbidden:
		return 3
	case http.StatusNotFound:
		return 4
	case http.StatusConflict:
		return 5
	default:
		return 1
	}
}

func (r *Runner) env(key string) string {
	if r.Getenv != nil {
		return r.Getenv(key)
	}
	return os.Getenv(key)
}

func (r *Runner) out() io.Writer {
	if r.Stdout != nil {
		return r.Stdout
	}
	return os.Stdout
}

func (r *Runner) errOut() io.Writer {
	if r.Stderr != nil {
		return r.Stderr
	}
	return os.Stderr
}

func (r *Runner) in() io.Reader {
	if r.Stdin != nil {
		return r.Stdin
	}
	return os.Stdin
}

func (r *Runner) resolveDispatcher(serverURL string) (router.Dispatcher, error) {
	if serverURL == "" {
		serverURL = strings.TrimSpace(r.env("BRAIN_URL"))
	}
	if serverURL != "" {
		return router.NewRemoteClient(serverURL, r.HTTPClient)
	}
	if r.Dispatcher == nil {
		return nil, &router.Error{Code: "unavailable", Status: http.StatusServiceUnavailable, Message: "no in-process router or --server URL configured"}
	}
	return r.Dispatcher, nil
}

func (r *Runner) resolveAuth(opToken, userToken string) router.Auth {
	if opToken == "" {
		opToken = strings.TrimSpace(r.env("BRAIN_OPERATOR_TOKEN"))
	}
	if userToken == "" {
		userToken = strings.TrimSpace(r.env("BRAIN_USER_TOKEN"))
	}
	return router.Auth{
		OperatorToken: opToken,
		UserToken:     userToken,
	}
}

func resolveScope(raw, projectID string) (router.Scope, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		if projectID != "" {
			return router.ScopeProject, nil
		}
		return router.ScopeSystem, nil
	case string(router.ScopeSystem):
		return router.ScopeSystem, nil
	case string(router.ScopeProject):
		return router.ScopeProject, nil
	default:
		return "", &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "scope must be 'system' or 'project'"}
	}
}

// Run parses and executes one CLI command (`ops`, `call`, or `mcp`) through
// the unified router.Dispatcher, formatting results for terminal or JSON output.
func (r *Runner) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "usage: brain <ops|call|mcp> [flags]"}
	}
	switch args[0] {
	case "ops", "list":
		return r.runList(ctx, args[1:])
	case "call":
		return r.runCall(ctx, args[1:])
	case "mcp":
		return r.runMCP(ctx, args[1:])
	default:
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "unknown CLI command: " + args[0]}
	}
}

func (r *Runner) runList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ops", flag.ContinueOnError)
	fs.SetOutput(r.errOut())
	scopeFlag := fs.String("scope", "", "Router scope: system or project")
	projectID := fs.String("project", "", "Project ID or slug (implies project scope)")
	serverURL := fs.String("server", "", "Remote Brain server base URL (or BRAIN_URL)")
	token := fs.String("token", "", "Operator session bearer token (or BRAIN_OPERATOR_TOKEN)")
	userToken := fs.String("user-token", "", "End-user session bearer token (or BRAIN_USER_TOKEN)")
	asJSON := fs.Bool("json", false, "Emit machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: err.Error()}
	}
	if fs.NArg() != 0 {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "unexpected positional arguments"}
	}
	scope, err := resolveScope(*scopeFlag, *projectID)
	if err != nil {
		return err
	}
	disp, err := r.resolveDispatcher(*serverURL)
	if err != nil {
		return err
	}
	ops, err := disp.ListOperations(ctx, scope, *projectID, r.resolveAuth(*token, *userToken))
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(r.out())
		enc.SetIndent("", "  ")
		return enc.Encode(ops)
	}
	tw := tabwriter.NewWriter(r.out(), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "OPERATION\tSCOPE\tAUTH\tCONFIRM\tSUMMARY")
	for _, op := range ops {
		confirm := "no"
		if op.RequiresConfirmation {
			confirm = "yes"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", op.Name, op.Scope, op.Auth, confirm, op.Summary)
	}
	return tw.Flush()
}

func (r *Runner) runCall(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("call", flag.ContinueOnError)
	fs.SetOutput(r.errOut())
	scopeFlag := fs.String("scope", "", "Router scope: system or project")
	projectID := fs.String("project", "", "Project ID or slug (implies project scope)")
	inputStr := fs.String("input", "", "JSON object payload")
	inputFile := fs.String("input-file", "", "Path to JSON object payload file")
	confirm := fs.Bool("confirm", false, "Explicitly confirm destructive actions")
	serverURL := fs.String("server", "", "Remote Brain server base URL (or BRAIN_URL)")
	token := fs.String("token", "", "Operator session bearer token (or BRAIN_OPERATOR_TOKEN)")
	userToken := fs.String("user-token", "", "End-user session bearer token (or BRAIN_USER_TOKEN)")
	asJSON := fs.Bool("json", false, "Emit compact JSON output")

	// Allow `brain call <op> --flags...` as well as `brain call --flags... <op>`.
	var opName string
	parseArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		opName = args[0]
		parseArgs = args[1:]
	}
	if err := fs.Parse(parseArgs); err != nil {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: err.Error()}
	}
	remaining := fs.Args()
	if opName == "" && len(remaining) > 0 {
		opName = remaining[0]
		remaining = remaining[1:]
	}
	if len(remaining) != 0 {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "unexpected positional arguments"}
	}
	if strings.TrimSpace(opName) == "" {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "operation name required"}
	}
	scope, err := resolveScope(*scopeFlag, *projectID)
	if err != nil {
		return err
	}
	var payload []byte
	if *inputFile != "" {
		if *inputStr != "" {
			return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "specify either --input or --input-file, not both"}
		}
		payload, err = os.ReadFile(*inputFile)
		if err != nil {
			return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: err.Error()}
		}
	} else if strings.TrimSpace(*inputStr) != "" {
		payload = []byte(*inputStr)
	}

	disp, err := r.resolveDispatcher(*serverURL)
	if err != nil {
		return err
	}
	res, err := disp.Execute(ctx, router.Request{
		Operation: opName,
		Scope:     scope,
		ProjectID: *projectID,
		Input:     payload,
		Confirmed: *confirm,
		Auth:      r.resolveAuth(*token, *userToken),
		Surface:   "cli",
	})
	if err != nil {
		if *asJSON {
			if rErr, ok := router.AsError(err); ok {
				_ = json.NewEncoder(r.errOut()).Encode(map[string]any{
					"status":  "error",
					"code":    rErr.Code,
					"message": rErr.Message,
				})
			}
		}
		return err
	}
	raw, err := res.MarshalJSONBytes()
	if err != nil {
		return err
	}
	if res.NoContent || len(bytes.TrimSpace(raw)) == 0 {
		if *asJSON {
			_, err = fmt.Fprintln(r.out(), `{"status":"success"}`)
		} else {
			_, err = fmt.Fprintln(r.out(), "ok")
		}
		return err
	}
	if *asJSON {
		_, err = fmt.Fprintln(r.out(), string(raw))
		return err
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		_, err = fmt.Fprintln(r.out(), pretty.String())
		return err
	}
	_, err = fmt.Fprintln(r.out(), string(raw))
	return err
}

func (r *Runner) runMCP(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(r.errOut())
	scopeFlag := fs.String("scope", "", "Router scope: system or project")
	projectID := fs.String("project", "", "Project ID or slug (implies project scope)")
	serverURL := fs.String("server", "", "Remote Brain server base URL (or BRAIN_URL)")
	token := fs.String("token", "", "Operator session bearer token (or BRAIN_OPERATOR_TOKEN)")
	userToken := fs.String("user-token", "", "End-user session bearer token (or BRAIN_USER_TOKEN)")
	if err := fs.Parse(args); err != nil {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: err.Error()}
	}
	if fs.NArg() != 0 {
		return &router.Error{Code: "bad_request", Status: http.StatusBadRequest, Message: "unexpected positional arguments"}
	}
	scope, err := resolveScope(*scopeFlag, *projectID)
	if err != nil {
		return err
	}
	disp, err := r.resolveDispatcher(*serverURL)
	if err != nil {
		return err
	}
	srv := mcp.NewServer(disp)
	return srv.ServeStdio(ctx, r.in(), r.out(), scope, *projectID, r.resolveAuth(*token, *userToken))
}
