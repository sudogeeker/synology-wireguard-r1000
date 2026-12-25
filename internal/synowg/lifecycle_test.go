package synowg

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTypedRequests(t *testing.T) {
	for _, r := range []Request{
		{Action: "status", Config: "anything"}, {Action: "preview", Name: "../wg0"},
		{Action: "up", Name: "wg0", Token: strings.Repeat("a", 25)}, {Action: "backup", Update: []byte{1}},
		{Action: "shell"}, {Action: "package-stop", Target: "10.7.0.1"},
		{Action: "edit", Config: strings.Repeat("x", maxConfig+1)}, {Action: "down", Peer: sampleKey()},
	} {
		if r.valid() {
			t.Errorf("accepted invalid payload for %q", r.Action)
		}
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

func TestRecoveryAfterInterruptedCommit(t *testing.T) {
	c, err := Parse(sampleProfile())
	if err != nil {
		t.Fatal(err)
	}
	s := testStore(t)
	m := newManager(s, "", nil)
	j := &journal{Index: 5, Alias: "synowg-" + nonce(), Complete: true, TrialUntil: time.Now().Add(-time.Second).Unix(), Draft: true, RestorePrevious: true}
	if err = m.writeJournal("wg0", j); err != nil {
		t.Fatal(err)
	}
	p := &profile{Verified: true, Current: settings(c), ConfirmedAlias: j.Alias}
	if err = s.save("wg0", p); err != nil {
		t.Fatal(err)
	}
	actual, err := m.readJournal("wg0")
	if err != nil || actual.TrialUntil != 0 || actual.RestorePrevious || actual.Draft {
		t.Fatal("committed profile could be rolled back by a stale journal")
	}
	j.Alias = "synowg-" + nonce()
	if err = m.writeJournal("wg0", j); err != nil {
		t.Fatal(err)
	}
	actual, err = m.readJournal("wg0")
	if err != nil || actual.TrialUntil == 0 || !actual.Draft {
		t.Fatal("commit accepted for a different device")
	}
	if err = atomicFile(filepath.Join(s.run, "wg0.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = m.readJournal("wg0"); err == nil {
		t.Fatal("empty ownership record accepted")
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
