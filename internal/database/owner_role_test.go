package database

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// A panel from before restricted admins has users without a role. Only the oldest one may
// come out of the upgrade as the main admin, and a restart must not promote anyone else.
func TestUpgradeMakesTheOldestUserTheMainAdmin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-xi.db")
	open := func() {
		t.Helper()
		if err := InitDB(path); err != nil {
			t.Fatal(err)
		}
	}
	open()
	t.Cleanup(func() { _ = CloseDB() })
	if err := GetDB().Exec("UPDATE users SET role = ''").Error; err != nil {
		t.Fatal(err)
	}
	if err := GetDB().Create(&model.User{Username: "second", Password: "x"}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := CloseDB(); err != nil {
			t.Fatal(err)
		}
		open()
		var owners []int
		if err := GetDB().Model(&model.User{}).Where("role = ?", model.UserRoleOwner).Pluck("id", &owners).Error; err != nil {
			t.Fatal(err)
		}
		if len(owners) != 1 || owners[0] != 1 {
			t.Fatalf("main admins = %v, want [1]", owners)
		}
	}
}
