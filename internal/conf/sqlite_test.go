package conf

import (
	"path/filepath"
	"testing"
)

func TestSQLiteStoreRoundTrip(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "iptv.db")
	st := Store{Path: dbPath}

	c := Default()
	c.Settings.Port = 6789
	c.Settings.HTTPIfaces = []string{"eth1"}
	c.Groups = []string{"央视", "卫视"}
	c.Channels = []Channel{
		{
			ID: "cctv1",
			ChannelInput: ChannelInput{
				Name:    "CCTV-1",
				Group:   "央视",
				Enabled: true,
				Sources: []Source{{URL: "udp://239.0.0.1:5000"}},
			},
		},
	}
	c.Uplinks = []Uplink{
		{ID: "u1", UplinkInput: UplinkInput{Port: "eth0", Subs: []Sub{{VID: 0, Proto: "dhcp"}}}},
	}

	if err := st.Save(c); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, err := st.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got.Settings.Port != 6789 {
		t.Fatalf("expected port 6789, got %d", got.Settings.Port)
	}
	if len(got.Settings.HTTPIfaces) != 1 || got.Settings.HTTPIfaces[0] != "eth1" {
		t.Fatalf("unexpected http_ifaces: %v", got.Settings.HTTPIfaces)
	}
	if len(got.Channels) != 1 || got.Channels[0].ID != "cctv1" {
		t.Fatalf("unexpected channels: %+v", got.Channels)
	}
	if len(got.Uplinks) != 1 || got.Uplinks[0].Port != "eth0" {
		t.Fatalf("unexpected uplinks: %+v", got.Uplinks)
	}
	if len(got.Groups) != 2 {
		t.Fatalf("unexpected groups: %v", got.Groups)
	}
}
