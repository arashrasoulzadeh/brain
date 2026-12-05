package database_test

import (
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/execution"
)

func TestUTCCronParsingAndNextOccurrence(t *testing.T) {
	cron, err := database.ParseUTCCron("*/15 0-6 1,15 * 1-5")
	if err != nil {
		t.Fatalf("valid cron rejected: %v", err)
	}
	base := time.Date(2026, time.May, 1, 0, 5, 30, 0, time.UTC) // Friday May 1, 2026
	next, err := cron.NextAfter(base)
	if err != nil {
		t.Fatalf("NextAfter failed: %v", err)
	}
	want := time.Date(2026, time.May, 1, 0, 15, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("got next=%s, want %s", next, want)
	}

	// Sunday specified as 7 must match weekday 0.
	sunCron, err := database.ParseUTCCron("0 12 * * 7")
	if err != nil {
		t.Fatalf("sunday 7 cron rejected: %v", err)
	}
	sat := time.Date(2026, time.May, 2, 13, 0, 0, 0, time.UTC) // Saturday
	nextSun, err := sunCron.NextAfter(sat)
	if err != nil || nextSun.Weekday() != time.Sunday || nextSun.Hour() != 12 || nextSun.Minute() != 0 {
		t.Fatalf("unexpected sunday occurrence: %s err=%v", nextSun, err)
	}

	// Reject malformed expressions.
	for _, bad := range []string{"", "* * *", "* * * * * *", "60 * * * *", "*/0 * * * *", "10-5 * * * *"} {
		if _, err := database.ParseUTCCron(bad); err == nil {
			t.Fatalf("expected invalid cron %q to be rejected", bad)
		}
	}
}

func TestExecutionTriggerAndWorkflowHostCallAdmission(t *testing.T) {
	makeReq := func(entrypoint, caller string) execution.Request {
		return execution.Request{
			ID:        "req-1",
			ProjectID: "alpha",
			Runtime:   execution.Runtime{Kind: execution.UserFunctionRuntimeKind},
			Artifact:  execution.Artifact{ProjectID: "alpha", Entrypoint: entrypoint},
			Auth: execution.Authorization{
				ProjectID:      "alpha",
				Caller:         caller,
				OriginalCaller: caller,
				Capability:     entrypoint,
				Resource:       "fn-name",
			},
		}
	}

	trigReq := makeReq("functions.trigger", "trigger:alpha:daily_rollup")
	for _, op := range []string{"database.records.get", "database.records.list", "database.records.insert", "database.records.update", "database.records.delete"} {
		if !execution.FunctionHostCallAllowed(trigReq, op) {
			t.Fatalf("expected trigger host call %s to be allowed", op)
		}
	}
	if execution.FunctionHostCallAllowed(trigReq, "tables.drop") {
		t.Fatal("unexpected non-record operation allowed for trigger")
	}

	wfReq := makeReq("functions.workflow", "workflow:alpha:order_flow")
	if !execution.FunctionHostCallAllowed(wfReq, "database.records.insert") {
		t.Fatal("expected workflow host call insert to be allowed")
	}

	// Cross-project principal must fail closed.
	crossProj := makeReq("functions.trigger", "trigger:beta:daily_rollup")
	if execution.FunctionHostCallAllowed(crossProj, "database.records.list") {
		t.Fatal("expected cross-project trigger principal to be denied")
	}
	// Mismatched entrypoint/principal prefix must fail closed.
	mismatched := makeReq("functions.trigger", "workflow:alpha:order_flow")
	if execution.FunctionHostCallAllowed(mismatched, "database.records.list") {
		t.Fatal("expected workflow principal on trigger entrypoint to be denied")
	}
}
