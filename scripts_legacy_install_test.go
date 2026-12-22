package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const legacyUnit = `[Service]
EnvironmentFile=-/etc/default/x-ui
WorkingDirectory=/usr/local/x-ui/
ExecStart=/usr/local/x-ui/x-ui
ReadWritePaths=-/etc/x-ui -/usr/local/x-ui -/var/log/x-ui
`

func writeLegacyInstall(t *testing.T) string {
	t.Helper()
	root := realTempDir(t)
	for path, body := range map[string]string{
		"etc/x-ui/x-ui.db":                               "clients",
		"etc/x-ui/x-ui.db-wal":                           "wal",
		"etc/x-ui/node_token_key.json":                   "key",
		"etc/default/x-ui":                               "XUI_MAIN_FOLDER=/usr/local/x-ui\nXUI_DB_FOLDER=\"/etc/x-ui\"\nXUI_DB_DSN=postgres://x-ui:p@h/x-ui-db\n",
		"etc/systemd/system/x-ui.service":                legacyUnit,
		"etc/systemd/system/x-ui.service.d/20-mine.conf": "[Service]\nReadWritePaths=-/etc/x-ui/extra\n",
		"etc/fail2ban/jail.d/3x-ipl.conf":                "logpath=/var/log/x-ui/3xipl.log\n",
		"usr/local/x-ui/x-ui":                            "binary",
		"usr/local/x-ui/x-ui.sh":                         "menu",
		"usr/local/x-ui/bin/geoip_custom.dat":            "geo",
		"usr/bin/x-ui":                                   "menu",
		"var/log/x-ui/3xipl.log":                         "log",
	} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// snapshotTree maps every path below root to its content or link target.
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case rel == "calls" || strings.HasPrefix(rel, "var/backups"):
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			tree[rel] = "-> " + target
			return err
		case !d.IsDir():
			data, err := os.ReadFile(path)
			tree[rel] = string(data)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// legacyHelpers is the embedded helper block, confined to $TEST_ROOT.
func legacyHelpers(t *testing.T) string {
	t.Helper()
	lib, err := os.ReadFile("scripts/lib/legacy-install.sh")
	if err != nil {
		t.Fatal(err)
	}
	return string(lib) + "\nlegacy_fs_root=\"${TEST_ROOT:-$TEST_SETTINGS_DIR}\"\n"
}

func runLegacyMigration(t *testing.T, root, setup string) (string, []string, error) {
	t.Helper()
	bash := requireBash(t)
	driver := `set -u
red= green= yellow= plain= release=debian
xui_service="$TEST_ROOT/etc/systemd/system"
xui_folder="$TEST_ROOT/usr/local/x-xi"
systemctl() { printf 'systemctl %s\n' "$*" >> "$TEST_ROOT/calls"; }
` + legacyHelpers(t) + setup + `
migrate_legacy_install
`
	cmd := exec.CommandContext(t.Context(), bash, "-c", driver)
	cmd.Env = append(filterEnv(os.Environ(), "XUI_", "TEST_"), "TEST_ROOT="+root)
	out, runErr := cmd.CombinedOutput()
	calls, _ := os.ReadFile(filepath.Join(root, "calls"))
	return string(out), strings.Fields(strings.ReplaceAll(string(calls), "systemctl ", "")), runErr
}

func assertMigrated(t *testing.T, root string) {
	t.Helper()
	tree := snapshotTree(t, root)
	want := map[string]string{
		"etc/x-xi/x-ui.db":             "clients",
		"etc/x-xi/x-ui.db-wal":         "wal",
		"etc/x-xi/node_token_key.json": "key",
		"etc/x-ui":                     "-> /etc/x-xi",
		"etc/default/x-xi":             "XUI_MAIN_FOLDER=/usr/local/x-xi\nXUI_DB_FOLDER=\"/etc/x-xi\"\nXUI_DB_DSN=postgres://x-ui:p@h/x-ui-db\n",
		"etc/systemd/system/x-xi.service": strings.ReplaceAll(
			legacyUnit, "x-ui", "x-xi"),
		"etc/systemd/system/x-ui.service":                "-> x-xi.service",
		"etc/systemd/system/x-xi.service.d/20-mine.conf": "[Service]\nReadWritePaths=-/etc/x-xi/extra\n",
		"etc/fail2ban/jail.d/3x-ipl.conf":                "logpath=/var/log/x-xi/3xipl.log\n",
		"usr/local/x-xi/x-xi":                            "binary",
		"usr/local/x-xi/x-xi.sh":                         "menu",
		"usr/local/x-xi/bin/geoip_custom.dat":            "geo",
		"usr/local/x-ui":                                 "-> /usr/local/x-xi",
		"usr/bin/x-xi":                                   "menu",
		"usr/bin/x-ui":                                   "-> /usr/bin/x-xi",
		"var/log/x-xi/3xipl.log":                         "log",
		"var/log/x-ui":                                   "-> /var/log/x-xi",
	}
	compareTrees(t, tree, want)
}

func compareTrees(t *testing.T, got, want map[string]string) {
	t.Helper()
	keys := map[string]bool{}
	for k := range got {
		keys[k] = true
	}
	for k := range want {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		if got[k] != want[k] {
			t.Errorf("%s = %q, want %q", k, got[k], want[k])
		}
	}
}

func TestLegacyInstallMovesToNewNames(t *testing.T) {
	root := writeLegacyInstall(t)
	out, calls, err := runLegacyMigration(t, root, "")
	if err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	assertMigrated(t, root)
	if got := strings.Join(calls, " "); !strings.HasPrefix(got, "is-active --quiet x-ui stop x-ui disable x-ui") {
		t.Errorf("systemctl calls = %q", got)
	}
	backups, _ := filepath.Glob(filepath.Join(root, "var/backups/*/files", root, "etc/x-ui/x-ui.db"))
	if len(backups) != 1 {
		t.Fatalf("database backups = %v, want one", backups)
	}
}

func TestLegacyInstallRollsBackOnConflict(t *testing.T) {
	root := writeLegacyInstall(t)
	if err := os.MkdirAll(filepath.Join(root, "etc/systemd/system/x-xi.service.d/dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, root)
	out, calls, err := runLegacyMigration(t, root, "")
	if err == nil {
		t.Fatalf("migration over an existing x-xi path must fail\n%s", out)
	}
	compareTrees(t, snapshotTree(t, root), before)
	if got := strings.Join(calls, " "); !strings.HasSuffix(got, "enable x-ui start x-ui") {
		t.Errorf("the previous service was not brought back: %q", got)
	}
}

func TestLegacyInstallResumesAfterInterruption(t *testing.T) {
	for _, step := range []string{
		"sed() { kill -9 $$; }",
		"legacy_move_unit() { kill -9 $$; }",
	} {
		root := writeLegacyInstall(t)
		if _, _, err := runLegacyMigration(t, root, step); err == nil {
			t.Fatal("the first run was not interrupted")
		}
		out, _, err := runLegacyMigration(t, root, "")
		if err != nil {
			t.Fatalf("resume: %v\n%s", err, out)
		}
		assertMigrated(t, root)
	}
}

func TestLegacyInstallLeavesNewInstallAlone(t *testing.T) {
	root := writeLegacyInstall(t)
	unit := filepath.Join(root, "etc/systemd/system/x-xi.service")
	if err := os.WriteFile(unit, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, root)
	if out, calls, err := runLegacyMigration(t, root, ""); err != nil || len(calls) != 0 {
		t.Fatalf("err=%v calls=%v\n%s", err, calls, out)
	}
	compareTrees(t, snapshotTree(t, root), before)
}

func TestLegacyEnvDefaultsFollowTheFolders(t *testing.T) {
	root := writeLegacyInstall(t)
	env := "XUI_MAIN_FOLDER=/usr/local/x-ui\nXUI_DB_FOLDER=/data/x-ui\nXUI_LOG_FOLDER=/var/log/x-ui/panel\n"
	if err := os.WriteFile(filepath.Join(root, "etc/default/x-ui"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err := runLegacyMigration(t, root, `legacy_load_env; echo "$XUI_MAIN_FOLDER $XUI_DB_FOLDER $XUI_LOG_FOLDER"; exit 0`)
	if want := "/usr/local/x-xi /data/x-ui /var/log/x-xi/panel\n"; err != nil || out != want {
		t.Fatalf("env = %q (%v), want %q", out, err, want)
	}
}

func TestStandaloneScriptsEmbedCurrentHelpers(t *testing.T) {
	bash := requireBash(t)
	if out, err := exec.CommandContext(t.Context(), bash, "scripts/sync-shell-helpers.sh", "--check").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
