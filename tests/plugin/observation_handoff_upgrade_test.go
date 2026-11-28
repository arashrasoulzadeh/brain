package plugin_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"brain/internal/plugin"
)

func TestObservationHandoffMetadataUpgradePreservesReceipts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE plugin_observation_handoffs (
project_id TEXT NOT NULL,publisher TEXT NOT NULL,observation_id TEXT NOT NULL,digest TEXT NOT NULL,created_at INTEGER NOT NULL,
PRIMARY KEY(project_id,publisher,observation_id));
INSERT INTO plugin_observation_handoffs VALUES('alpha','source','stable','digest',123)`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		storage, err := plugin.OpenSQLiteStorage(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.Close(); err != nil {
			t.Fatal(err)
		}
	}
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var digest string
	var sequence, retry int64
	if err := db.QueryRow("SELECT digest,source_sequence,reclaim_after FROM plugin_observation_handoffs WHERE project_id='alpha' AND observation_id='stable'").Scan(&digest, &sequence, &retry); err != nil || digest != "digest" || sequence != 0 || retry != 0 {
		t.Fatalf("receipt migration: %s %d %d %v", digest, sequence, retry, err)
	}
}
