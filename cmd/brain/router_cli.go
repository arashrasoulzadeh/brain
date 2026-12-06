package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"brain/internal/cli"
)

func isRouterCLICommand(arg string) bool {
	switch arg {
	case "ops", "list", "call", "mcp":
		return true
	default:
		return false
	}
}

func hasRemoteServerFlag(args []string) bool {
	if strings.TrimSpace(os.Getenv("BRAIN_URL")) != "" {
		return true
	}
	for _, a := range args {
		if a == "--server" || strings.HasPrefix(a, "--server=") || a == "-server" || strings.HasPrefix(a, "-server=") {
			return true
		}
	}
	return false
}

func runRouterCLI(args []string) int {
	runner := &cli.Runner{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
	}
	if !hasRemoteServerFlag(args[1:]) {
		server, err := productionServerWithCluster(nil)
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer server.Close()
		runner.Dispatcher = server.Router()
	}
	if err := runner.Run(context.Background(), args); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return cli.ExitCode(err)
	}
	return 0
}
