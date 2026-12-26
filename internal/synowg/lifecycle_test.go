package synowg

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTypedRequests(t *testing.T) {
	minutes := uint16(5)
	for _, r := range []Request{
		{Action: "status", Config: "anything"}, {Action: "preview", Name: "../wg0"},
		{Action: "up", Name: "wg0", Token: strings.Repeat("a", 25)}, {Action: "backup", Update: []byte{1}},
		{Action: "watchdog", Name: "wg0"}, {Action: "watchdog", Minutes: &minutes}, {Action: "up", Name: "wg0", Minutes: &minutes},
		{Action: "confirm"}, {Action: "cancel"}, {Action: "helper-rollback"}, {Action: "rollback", Name: "wg0"},
		{Action: "shell"}, {Action: "package-stop", Target: "10.7.0.1"},
		{Action: "edit", Config: strings.Repeat("x", maxConfig+1)}, {Action: "down", Peer: sampleKey()},
	} {
		if r.valid() {
			t.Errorf("accepted invalid payload for %q", r.Action)
		}
	}
	if !(Request{Action: "watchdog", Name: "wg0", Minutes: &minutes}).valid() {
		t.Fatal("rejected typed watchdog request")
	}
	if !(Request{Action: "new", Name: "wg0", Config: "[Interface]\nAddress=10.7.0.1"}).valid() {
		t.Fatal("rejected valid tunnel request")
	}
}

func TestDSMStopWinsOverRunningUnit(t *testing.T) {
	active := true
	s := server{active: func() bool { return active }, stopped: true}
	if s.running() || s.running() {
		t.Fatal("stopped package revived while unit was still stopping")
	}
	active = false
	if s.running() {
		t.Fatal("inactive DSM unit")
	}
	active = true
	if !s.running() {
		t.Fatal("subsequent administrator start not recognized")
	}
}

func TestAppliedLegacyEditSurvivesUpgrade(t *testing.T) {
	c, err := Parse(sampleProfile())
	if err != nil {
		t.Fatal(err)
	}
	s := testStore(t)
	m := newManager(s, "", nil)
	// This is the on-disk shape of a 0005 link waiting for confirmation.
	data := []byte(`{"Index":5,"Alias":"synowg-123456789012345678901234","Complete":true,"Draft":true,"TrialUntil":1,"RestorePrevious":true}`)
	if err = atomicFile(filepath.Join(s.run, "wg0.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	p := &profile{Current: settings(c), Verified: true, Enabled: true}
	c.MTU = 1310
	edited := settings(c)
	p.Draft = &edited
	if err = s.save("wg0", p); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = m.boot(); err != nil {
			t.Fatal(err)
		}
		p, err = s.load("wg0")
		if err != nil || p.Draft != nil || !p.Enabled || p.Current.Text != edited.Text {
			t.Fatal("upgrade discarded the active configuration")
		}
	}
	if err = atomicFile(filepath.Join(s.run, "wg0.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = m.readJournal("wg0"); err == nil {
		t.Fatal("empty ownership record accepted")
	}
}

func TestPortWatchThreshold(t *testing.T) {
	const start = 10_000
	stamps := map[string]int64{"active": start + 50, "unknown": 0}
	if portDue(nil, start, start+70, 60) || portDue(stamps, start, start+59, 60) ||
		!portDue(stamps, start, start+60, 60) {
		t.Fatal("incorrect first handshake grace period or empty peer list")
	}
	stamps["unknown"] = start - 60
	if !portDue(stamps, start, start, 60) {
		t.Fatal("one stale peer should trigger an interface-wide port change")
	}
	stamps["unknown"] = start - 59
	if portDue(stamps, start, start, 60) {
		t.Fatal("premature port change")
	}
}

func TestStatusAgeAndBackoff(t *testing.T) {
	const now = 1764000000
	for stamp, want := range map[int64]string{0: "never", now + 1: "stale", now - 180: "recent", now - 181: "stale"} {
		if got := handshakeState(stamp, now); got != want {
			t.Errorf("expected %s got %s", want, got)
		}
	}
	m := newManager(testStore(t), "", nil)
	for _, seconds := range []int{5, 10, 20, 40, 80, 160, 300, 300} {
		m.later("wg0", errors.New("temporarily unavailable"))
		if m.wanted["wg0"].delay != time.Duration(seconds)*time.Second {
			t.Fatal("unexpected retry rate")
		}
	}
	if err := m.stopAll(); err != nil || len(m.wanted) != 0 {
		t.Fatal("stop left automatic work scheduled")
	}
}

func TestNewAuthorizationRequiresExplicitBootChoice(t *testing.T) {
	s := testStore(t)
	s.grant = nonce()
	c, err := Parse(sampleProfile())
	if err != nil {
		t.Fatal(err)
	}
	p := &profile{Current: settings(c), Verified: true, Enabled: true}
	if err := s.save("wg0", p); err != nil {
		t.Fatal(err)
	}
	if current, err := s.load("wg0"); err != nil || !current.Enabled {
		t.Fatal("lost authorized boot selection")
	}
	s.grant = nonce()
	restored, err := s.load("wg0")
	if err != nil || restored.Enabled || restored.Current.Text != p.Current.Text {
		t.Fatal("authorization must retain the key and invalidate the old startup selection")
	}
}
