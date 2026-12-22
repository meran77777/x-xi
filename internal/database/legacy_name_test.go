package database

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// legacyDBWithWAL leaves a row that exists only in the write-ahead log.
func legacyDBWithWAL(t *testing.T, dir string) string {
	t.Helper()
	live := filepath.Join(dir, "live.db")
	db, err := sql.Open("sqlite3", live+"?_journal_mode=WAL")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		"CREATE TABLE users (username TEXT)", "PRAGMA wal_checkpoint(TRUNCATE)",
		"INSERT INTO users VALUES ('kept')",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	legacy := filepath.Join(dir, "x-ui.db")
	for _, suffix := range []string{"", "-wal"} {
		data, err := os.ReadFile(live + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(legacy+suffix, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return legacy
}

func readUsername(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow("SELECT username FROM users").Scan(&name); err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return name
}

func TestAdoptLegacySQLiteKeepsWALRows(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		dir := t.TempDir()
		legacy, current := legacyDBWithWAL(t, dir), filepath.Join(dir, "x-xi.db")
		if interrupted {
			if err := os.Rename(legacy+"-wal", current+"-wal"); err != nil {
				t.Fatal(err)
			}
		}
		if err := AdoptLegacySQLite(t.Context(), legacy, current); err != nil {
			t.Fatal(err)
		}
		if got := readUsername(t, current); got != "kept" {
			t.Fatalf("interrupted=%t: username = %q, want kept", interrupted, got)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "x-ui.db*")); len(left) != 0 {
			t.Fatalf("interrupted=%t: legacy files left behind: %v", interrupted, left)
		}
	}
}

func TestAdoptLegacySQLiteNeverReplacesCurrent(t *testing.T) {
	dir := t.TempDir()
	legacy, current := filepath.Join(dir, "x-ui.db"), filepath.Join(dir, "x-xi.db")
	for path, body := range map[string]string{legacy: "old", current: "new"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := AdoptLegacySQLite(t.Context(), legacy, current); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(current); string(got) != "new" {
		t.Fatalf("current database = %q, want new", got)
	}
}

func TestAdoptLegacySQLiteRefusesWhileLegacyPanelRuns(t *testing.T) {
	dir := t.TempDir()
	legacy, current := legacyDBWithWAL(t, dir), filepath.Join(dir, "x-xi.db")
	running, err := AcquireSQLiteMaintenance(t.Context(), legacy, false)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := AdoptLegacySQLite(ctx, legacy, current); !errors.Is(err, ErrMaintenanceBusy) {
		t.Fatalf("error = %v, want ErrMaintenanceBusy", err)
	}
	if _, err := os.Lstat(current); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database was renamed under a running panel: %v", err)
	}
}
