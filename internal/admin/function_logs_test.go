package admin

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

func TestFunctionLogSQLiteMigrationAndConcurrentInsert(t *testing.T) {
	t.Chdir(t.TempDir())
	defer func() {
		functionLogStore.Lock()
		defer functionLogStore.Unlock()
		if functionLogStore.db != nil {
			_ = functionLogStore.db.Close()
		}
		functionLogStore.db = nil
		functionLogStore.path = ""
	}()
	if err := os.MkdirAll(".local", 0700); err != nil {
		t.Fatal(err)
	}
	old := []FunctionLog{{ProjectID: "alpha", Name: "hello", RequestID: "legacy", CreatedAt: time.Now().UTC()}, {ProjectID: "beta", Name: "hello", RequestID: "other"}}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(functionLogsPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := openFunctionLogDB()
	if err != nil {
		t.Fatal(err)
	}
	if err = migrateFunctionLogs(db, functionLogsPath); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := insertFunctionLog(FunctionLog{ProjectID: "alpha", Name: "hello", RequestID: fmt.Sprint(i), DurationNanos: 12345}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	rows, err := readFunctionLogs("alpha", "hello")
	if err != nil || len(rows) != 33 || rows[0].RequestID != "legacy" {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	for _, row := range rows[1:] {
		if row.DurationNanos != 12345 {
			t.Fatal("lost precision")
		}
	}
	rows, err = readFunctionLogs("beta", "hello")
	if err != nil || len(rows) != 1 || rows[0].RequestID != "other" {
		t.Fatal(rows, err)
	}
	got, err := os.ReadFile(functionLogsPath)
	if err != nil || string(got) != string(raw) {
		t.Fatal("legacy file changed", err)
	}
}
