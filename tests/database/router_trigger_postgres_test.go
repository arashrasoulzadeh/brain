package database_test

import (
	"net/http"
	"testing"

	"brain/internal/database"
	"brain/internal/router"
)

func verifyRouterSchedulesAndTriggers(t *testing.T, alpha, beta string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	const schedule = "project.functions.schedules."
	const trigger = "project.functions.triggers."
	ok := func(pid, name string, input any) router.Response {
		t.Helper()
		res, err := call(pid, name, input)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}
	bad := func(name string, input any) {
		t.Helper()
		res, err := call(beta, name, input)
		if typed, valid := router.AsError(err); !valid || typed.Status != http.StatusBadRequest || typed.Code != "bad_request" || res.Data != nil {
			t.Fatalf("invalid %s accepted: %v", name, err)
		}
	}
	t.Run("schedule_router_crud", func(t *testing.T) {
		sched := database.FunctionSchedule{
			ScheduleID: "router_schedule", FunctionName: "router_fixture", PublishedVersion: 1,
			CronExpr: "*/5 * * * *", Enabled: true,
		}
		find := func(pid string) (database.FunctionSchedule, bool) {
			res := ok(pid, schedule+"list", map[string]any{})
			for _, row := range res.Data.(map[string]any)["schedules"].([]database.FunctionSchedule) {
				if row.ScheduleID == sched.ScheduleID {
					return row, true
				}
			}
			return database.FunctionSchedule{}, false
		}
		bad(schedule+"upsert", database.FunctionSchedule{})
		bad(schedule+"delete", map[string]any{"schedule_id": "invalid/id"})
		ok(beta, schedule+"upsert", sched)
		if row, found := find(beta); !found || !row.Enabled || row.NextRunAt.IsZero() || row.CronExpr != sched.CronExpr {
			t.Fatal("created schedule missing or invalid")
		}
		sched.Enabled = false
		sched.CronExpr = "*/10 * * * *"
		ok(beta, schedule+"upsert", sched)
		if row, found := find(beta); !found || row.Enabled || row.CronExpr != sched.CronExpr {
			t.Fatal("schedule update not persisted")
		}
		in := map[string]any{"schedule_id": sched.ScheduleID}
		if _, found := find(alpha); found || ok(alpha, schedule+"delete", in).Data.(map[string]any)["deleted"] != false {
			t.Fatal("foreign project could access schedule")
		}
		if ok(beta, schedule+"delete", in).Data.(map[string]any)["deleted"] != true {
			t.Fatal("schedule delete failed")
		}
		if _, found := find(beta); found || ok(beta, schedule+"delete", in).Data.(map[string]any)["deleted"] != false {
			t.Fatal("schedule deletion was not durable or idempotent")
		}
	})
	t.Run("trigger_router_crud", func(t *testing.T) {
		trg := database.RecordChangeTrigger{
			TriggerID: "router_trigger", TableName: "items", FunctionName: "router_fixture", PublishedVersion: 1,
			Operations: []string{"insert", "UPDATE"}, Filter: map[string]any{"name": "fixture"}, Enabled: true, MaxFanout: 4,
		}
		find := func(pid string) (database.RecordChangeTrigger, bool) {
			res := ok(pid, trigger+"list", map[string]any{})
			for _, row := range res.Data.(map[string]any)["triggers"].([]database.RecordChangeTrigger) {
				if row.TriggerID == trg.TriggerID {
					return row, true
				}
			}
			return database.RecordChangeTrigger{}, false
		}
		bad(trigger+"upsert", database.RecordChangeTrigger{})
		bad(trigger+"delete", map[string]any{"trigger_id": "invalid/id"})
		ok(beta, trigger+"upsert", trg)
		if row, found := find(beta); !found || !row.Enabled || row.MaxFanout != 4 || len(row.Operations) != 2 || row.Operations[0] != "INSERT" || row.Filter["name"] != "fixture" {
			t.Fatal("created trigger missing or invalid")
		}
		trg.Enabled = false
		trg.MaxFanout = 2
		ok(beta, trigger+"upsert", trg)
		if row, found := find(beta); !found || row.Enabled || row.MaxFanout != 2 {
			t.Fatal("trigger update not persisted")
		}
		in := map[string]any{"trigger_id": trg.TriggerID}
		if _, found := find(alpha); found || ok(alpha, trigger+"delete", in).Data.(map[string]any)["deleted"] != false {
			t.Fatal("foreign project could access trigger")
		}
		if ok(beta, trigger+"delete", in).Data.(map[string]any)["deleted"] != true {
			t.Fatal("trigger delete failed")
		}
		if _, found := find(beta); found || ok(beta, trigger+"delete", in).Data.(map[string]any)["deleted"] != false {
			t.Fatal("trigger deletion was not durable or idempotent")
		}
	})
}
