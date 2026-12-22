package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDataFolderKeepsLegacyVolume(t *testing.T) {
	cases := []struct {
		name       string
		current    []string
		legacy     []string
		wantLegacy bool
	}{
		{name: "fresh install"},
		{name: "legacy sqlite volume", legacy: []string{"x-ui.db"}, wantLegacy: true},
		{name: "legacy postgres volume holds only the key ring", legacy: []string{"node_token_key.json"}, wantLegacy: true},
		{name: "restore has moved the live file away", legacy: []string{"x-xi.db.backup"}, wantLegacy: true},
		{name: "both present", current: []string{"x-xi.db"}, legacy: []string{"x-ui.db"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			current, legacy := filepath.Join(root, "x-xi"), filepath.Join(root, "x-ui")
			for dir, names := range map[string][]string{current: tc.current, legacy: tc.legacy} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				for _, name := range names {
					if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			want := current
			if tc.wantLegacy {
				want = legacy
			}
			if got := resolveDataFolder(current, legacy); got != want {
				t.Fatalf("resolveDataFolder = %q, want %q", got, want)
			}
		})
	}
}
