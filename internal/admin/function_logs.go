package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"brain/internal/sqliteconfig"
	_ "modernc.org/sqlite"
)

const functionLogsPath = ".local/function-logs.json"
const functionLogDBPath = ".local/function-logs.sqlite"

// One cached database per working directory, with short transactions. The
// mutex guards initialization and test working-directory changes, not reads
// of history or authorization checks.
var functionLogStore struct {
	sync.Mutex
	path string
	db   *sql.DB
}

func openFunctionLogDB() (*sql.DB, error) {
	path, err := filepath.Abs(functionLogDBPath)
	if err != nil {
		return nil, err
	}
	functionLogStore.Lock()
	defer functionLogStore.Unlock()
	if functionLogStore.db != nil && functionLogStore.path == path {
		return functionLogStore.db, nil
	}
	if err = os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteconfig.DSN(path))
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	if _, err = db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return nil, err
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS function_logs (
		sequence INTEGER PRIMARY KEY,
		project_id TEXT NOT NULL,
		name TEXT NOT NULL,
		record_json TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS function_logs_project_name ON function_logs(project_id,name,sequence);
	CREATE INDEX IF NOT EXISTS function_logs_project ON function_logs(project_id,sequence);
	CREATE TABLE IF NOT EXISTS function_log_migrations (name TEXT PRIMARY KEY);`); err != nil {
		return nil, err
	}
	if err = migrateFunctionLogs(db, filepath.Join(filepath.Dir(path), filepath.Base(functionLogsPath))); err != nil {
		return nil, err
	}
	if functionLogStore.db != nil {
		_ = functionLogStore.db.Close()
	}
	functionLogStore.path, functionLogStore.db = path, db
	ok = true
	return db, nil
}

// Preserve the legacy file for rollback/backup; an atomic migration marker
// ensures restarting Brain cannot import the same records twice.
func migrateFunctionLogs(db *sql.DB, legacy string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var done int
	if err = tx.QueryRow("SELECT COUNT(*) FROM function_log_migrations WHERE name='legacy-json-v1'").Scan(&done); err != nil {
		return err
	}
	if done != 0 {
		return nil
	}
	data, err := os.ReadFile(legacy)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		var rows []FunctionLog
		if err = json.Unmarshal(data, &rows); err != nil {
			return err
		}
		stmt, err := tx.Prepare("INSERT INTO function_logs(project_id,name,record_json) VALUES(?,?,?)")
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, row := range rows {
			encoded, err := json.Marshal(row)
			if err != nil {
				return err
			}
			if _, err = stmt.Exec(row.ProjectID, row.Name, string(encoded)); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("INSERT INTO function_log_migrations(name) VALUES('legacy-json-v1')"); err != nil {
		return err
	}
	return tx.Commit()
}

func appendFunctionLog(entry FunctionLog) {
	if err := insertFunctionLog(entry); err != nil {
		// Preserve the existing best-effort execution-log contract, but make
		// persistence failures visible without logging payloads or credentials.
		log.Print("function execution log persistence failed")
	}
}

func insertFunctionLog(entry FunctionLog) error {
	db, err := openFunctionLogDB()
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO function_logs(project_id,name,record_json) VALUES(?,?,?)", entry.ProjectID, entry.Name, string(encoded))
	return err
}

func readFunctionLogs(projectID, name string) ([]FunctionLog, error) {
	db, err := openFunctionLogDB()
	if err != nil {
		return nil, err
	}
	query := "SELECT record_json FROM function_logs WHERE project_id=?"
	args := []any{projectID}
	if name != "" {
		query += " AND name=?"
		args = append(args, name)
	}
	rows, err := db.Query(query+" ORDER BY sequence", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]FunctionLog, 0)
	for rows.Next() {
		var encoded string
		var entry FunctionLog
		if err = rows.Scan(&encoded); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(encoded), &entry); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

// Duration uses nanoseconds when present while retaining the old API field.
func functionLogElapsed(started time.Time) (int64, int64) {
	d := time.Since(started)
	return d.Milliseconds(), d.Nanoseconds()
}
