package database

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// AdoptLegacySQLite renames a pre-x-xi database, journals included, unless a
// database with the new name already exists.
func AdoptLegacySQLite(ctx context.Context, legacyPath, dbPath string) error {
	if done, err := legacyAdopted(legacyPath, dbPath); done || err != nil {
		return err
	}
	lease, err := AcquireSQLiteMaintenance(ctx, legacyPath, true)
	if err != nil {
		return fmt.Errorf("lock %s: %w", legacyPath, err)
	}
	target, err := SQLiteDatabasePath(legacyPath)
	if err == nil {
		err = renameLegacySQLite(legacyPath, dbPath)
	}
	if err = errors.Join(err, lease.Close()); err != nil {
		return err
	}
	_ = os.Remove(target + ".maintenance-lock")
	_ = os.Remove(target + ".maintenance-intent")
	return nil
}

func legacyAdopted(legacyPath, dbPath string) (bool, error) {
	if _, err := os.Lstat(dbPath); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	_, err := os.Lstat(legacyPath)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	return false, err
}

// The journals move before the database: an interrupted run then still finds
// the legacy name, and committed transactions never lose their WAL.
func renameLegacySQLite(legacyPath, dbPath string) error {
	if done, err := legacyAdopted(legacyPath, dbPath); done || err != nil {
		return err
	}
	info, err := os.Lstat(legacyPath)
	if err != nil {
		return err
	}
	suffixes := []string{"-journal", "-wal", "-shm", ""}
	if info.Mode()&os.ModeSymlink != 0 {
		suffixes = []string{""}
	}
	for _, suffix := range suffixes {
		err := os.Rename(legacyPath+suffix, dbPath+suffix)
		if err != nil && (suffix == "" || !errors.Is(err, os.ErrNotExist)) {
			return err
		}
	}
	return nil
}
