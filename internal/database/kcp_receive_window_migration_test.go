package database

import (
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const kcpReceiveWindowSeeder = "KcpReceiveWindowFix"

func kcpStream(uplink, downlink int) string {
	return fmt.Sprintf(`{"kcpSettings":{"cwndMultiplier":1,"downlinkCapacity":%d,"maxSendingWindow":2097152,"mtu":1350,"tti":20,"uplinkCapacity":%d},"network":"kcp","security":"none"}`, downlink, uplink)
}

func forgetSeeder(t *testing.T, name string) {
	t.Helper()
	res := GetDB().Where("seeder_name = ?", name).Delete(&model.HistoryOfSeeders{})
	if res.Error != nil {
		t.Fatalf("clear seeder history: %v", res.Error)
	}
}

func assertStoredStream(t *testing.T, id int, want string) {
	t.Helper()
	var stored model.Inbound
	if err := GetDB().First(&stored, id).Error; err != nil {
		t.Fatalf("reload inbound: %v", err)
	}
	if stored.StreamSettings != want {
		t.Fatalf("stream settings\n got: %s\nwant: %s", stored.StreamSettings, want)
	}
}

// xray-core drops mKCP packets beyond the receive window, so inbounds still on the old
// default of 20 make a client repeat most of an upload on a busy or lossy link.
func TestKcpSeederWidensOnlyTheUntouchedReceiveWindow(t *testing.T) {
	initMigrateDB(t)
	node := 7
	cases := []struct {
		name         string
		nodeID       *int
		stream, want string
		id           int
	}{
		{name: "old default", stream: kcpStream(5, 20), want: kcpStream(5, 100)},
		{name: "own uplink", stream: kcpStream(50, 20), want: kcpStream(50, 20)},
		{name: "own downlink", stream: kcpStream(5, 50), want: kcpStream(5, 50)},
		{name: "copy of a node inbound", nodeID: &node, stream: kcpStream(5, 20), want: kcpStream(5, 20)},
	}
	for i := range cases {
		ib := seedInboundWithStream(t, fmt.Sprintf("kcp-%d", i), 8443+i, cases[i].stream)
		cases[i].id = ib.Id
		if err := GetDB().Model(ib).Update("node_id", cases[i].nodeID).Error; err != nil {
			t.Fatalf("assign node: %v", err)
		}
	}
	forgetSeeder(t, kcpReceiveWindowSeeder)

	if err := runSeeders(false); err != nil {
		t.Fatalf("runSeeders: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { assertStoredStream(t, tc.id, tc.want) })
	}
}

// An admin may want 20 again; neither a new install nor a migrated one may undo that on a restart.
func TestKcpSeederKeepsALaterChoiceOf20(t *testing.T) {
	initMigrateDB(t)
	chosen := kcpStream(5, 20)
	ib := seedInboundWithStream(t, "kcp-in", 8443, chosen)
	restart := func() {
		t.Helper()
		if err := runSeeders(false); err != nil {
			t.Fatalf("runSeeders: %v", err)
		}
	}

	restart()
	assertStoredStream(t, ib.Id, chosen)

	forgetSeeder(t, kcpReceiveWindowSeeder)
	restart()
	assertStoredStream(t, ib.Id, kcpStream(5, 100))
	if err := GetDB().Model(ib).Update("stream_settings", chosen).Error; err != nil {
		t.Fatalf("set the old value again: %v", err)
	}
	restart()
	assertStoredStream(t, ib.Id, chosen)
}
