package service

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// The request check runs before the write, so a client that changes hands in between must
// still be refused by the write itself.
func TestRestrictedWriteCannotTakeOverAClient(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-xi.db"))
	db := database.GetDB()
	for id, name := range map[int]string{2: "alice", 3: "bob"} {
		if err := db.Create(&model.User{Id: id, Username: name, Password: "x", Role: "admin"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, tag := range []string{"a", "b"} {
		if err := db.Create(&model.Inbound{Tag: tag, Port: 22001 + i, Protocol: model.VLESS, Settings: `{"clients":[]}`}).Error; err != nil {
			t.Fatal(err)
		}
	}
	payload := func(inbound int) *ClientCreatePayload {
		return &ClientCreatePayload{Client: model.Client{Email: "victim", SubID: "victim-sub", ID: "11111111-1111-4111-8111-111111111111"}, InboundIds: []int{inbound}}
	}
	if _, err := (&ClientService{OwnerUserID: 3}).Create(&InboundService{}, payload(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := (&ClientService{OwnerUserID: 2}).Create(&InboundService{}, payload(2)); !errors.Is(err, ErrClientNotOwned) {
		t.Fatalf("taking over the client: err = %v, want ErrClientNotOwned", err)
	}
	var owner model.ClientOwner
	if err := db.Take(&owner).Error; err != nil || owner.UserId != 3 {
		t.Fatalf("owner = %+v (%v), want user 3", owner, err)
	}
	var links int64
	if err := db.Model(&model.ClientInbound{}).Count(&links).Error; err != nil || links != 1 {
		t.Fatalf("attachments = %d (%v), want 1", links, err)
	}
}
