package synowg

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleKey() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func sampleProfile() string {
	return fmt.Sprintf("[Interface]\r\nPrivateKey = %s\r\nAddress = 10.42.0.2/24, fd42::2/128 # NAS\nMTU = 1400\nDNS = 10.42.0.1\n[Peer]\nPublicKey=%s\nPresharedKey = %s\nAllowedIPs = 10.42.0.1/32, fd42::1/128\nEndpoint = vpn.example.com:51820\nPersistentKeepalive = 25\n", sampleKey(), sampleKey(), sampleKey())
}

func TestParseAndRedact(t *testing.T) {
	c, err := Parse(sampleProfile())
	if err != nil {
		t.Fatal(err)
	}
	c.Target = "10.42.0.1:443"
	if err = c.Validate("wg0"); err != nil {
		t.Fatal(err)
	}
	if c.MTU != 1400 || len(c.Addresses) != 2 || c.Peers[0].Keepalive != 25 {
		t.Fatal("fields lost")
	}
	if strings.Contains(c.Text(true, true), "DNS") || strings.Contains(c.Text(true, true), "Address") {
		t.Fatal("wg data contains wg-quick fields")
	}
	encoded, _ := json.Marshal(Status{Name: "wg0", Config: c})
	for _, value := range []string{string(encoded), c.Text(false, false), c.ServerPeer(sampleKey())} {
		if strings.Contains(value, c.PrivateKey) || strings.Contains(value, c.Peers[0].PresharedKey) {
			t.Fatal("secret returned")
		}
	}
	next, err := Parse(c.Text(true, false))
	if err != nil || next.Text(true, false) != c.Text(true, false) {
		t.Fatal("round trip failed")
	}
	c.Target = "10.42.0.3:22"
	if c.Validate("wg0") == nil {
		t.Fatal("unauthorized test host accepted")
	}
}

func TestRejectUntrustedProfiles(t *testing.T) {
	good := sampleProfile()
	for _, field := range []string{"PreUp", "PostUp", "PreDown", "PostDown", "sAveConfig", "Unknown", "FwMark", "Table"} {
		for _, section := range []string{"[Interface]", "[Peer]"} {
			raw := strings.Replace(good, section, section+"\n"+field+" = true", 1)
			if _, err := Parse(raw); err == nil {
				t.Errorf("accepted %s in %s", field, section)
			}
		}
	}
	for _, bad := range []string{
		strings.Replace(good, "10.42.0.1/32", "0.0.0.0/0", 1),
		strings.Replace(good, "10.42.0.1/32", "10.42.0.0/24", 1),
		strings.Replace(good, "10.42.0.1/32", "10.42.0.1/32, 10.42.0.1/32", 1),
		strings.Replace(good, "fd42::1/128", "::/0", 1),
		strings.Replace(good, "vpn.example.com", "10.42.0.1", 1),
		strings.Replace(good, "vpn.example.com", "host;command", 1),
		strings.Replace(good, "1400", "575", 1),
		strings.Replace(good, "51820", "65536", 1),
		strings.Replace(good, "PrivateKey", "PrivateKey = redaction-canary\nPrivateKey", 1),
		good + strings.Repeat("z", maxConfig),
		good + "\x00",
	} {
		c, err := Parse(bad)
		if err == nil {
			err = c.Validate("wg0")
		}
		if err == nil || strings.Contains(err.Error(), "redaction-canary") {
			t.Fatal("unsafe profile handling")
		}
	}
	for _, name := range []string{"", "lo", "all", "default", "wg/0", "--help", "..", "../wg0", "wg0\n", "aaaaaaaaaaaaaaaa"} {
		if validName(name) {
			t.Errorf("unsafe device name %q", name)
		}
	}
}

func TestOptionalEndpointAndListenPort(t *testing.T) {
	base := strings.Replace(sampleProfile(), "Endpoint = vpn.example.com:51820\n", "", 1)
	addPort := func(port string) string {
		return strings.Replace(base, "[Interface]", "[Interface]\nListenPort = "+port, 1)
	}
	for _, profile := range []string{base, addPort(""), base + "Endpoint=\n", addPort("  ") + "Endpoint = # dynamic\n", addPort("0")} {
		c, err := Parse(profile)
		if err != nil || c.Validate("wg0") != nil || c.Port != 0 || c.Peers[0].Endpoint != "" {
			t.Fatal("optional port or endpoint required")
		}
		for _, text := range []string{c.Text(true, true), c.Text(false, false)} {
			if strings.Contains(text, "ListenPort") || strings.Contains(text, "Endpoint") {
				t.Fatal("unset field serialized")
			}
		}
	}
	for _, bad := range []string{addPort("65536"), addPort("-1"), base + "Endpoint = host\n", base + "Endpoint = host:0\n",
		base + "ListenPort =\n", base + "PostUp=\n", base + "Endpoint=\nEndpoint=other.test:9999\n",
		strings.Replace(base, "Address =", "Endpoint =\nAddress =", 1)} {
		if _, err := Parse(bad); err == nil {
			t.Fatal("invalid nonempty, misplaced or duplicate field accepted")
		}
	}
}

func TestEndpointAndDNSRouting(t *testing.T) {
	c, err := Parse(sampleProfile())
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"10.42.0.2", "10.42.0.1", "fd42::1", "::1", "127.0.0.1"} {
		if c.checkEndpoint(netip.MustParseAddr(ip)) == nil {
			t.Fatalf("unsafe resolved endpoint %s accepted", ip)
		}
	}
	if err := c.checkEndpoint(netip.MustParseAddr("192.0.2.3")); err != nil {
		t.Fatal(err)
	}
	const resolvers = "# DSM\nnameserver 192.168.15.1\nnameserver fd77::53\n"
	for _, route := range []string{"192.168.15.1/32", "192.168.0.0/16", "fd77::/64"} {
		if protectResolvers(resolvers, []netip.Prefix{netip.MustParsePrefix(route)}) == nil {
			t.Fatalf("route to DSM DNS accepted: %s", route)
		}
	}
	if err := protectResolvers(resolvers, c.Peers[0].Allowed); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{c.PrivateKey, c.Peers[0].PresharedKey} {
		c.Peers[0].PublicKey = input
		if err := c.Validate("wg0"); err == nil {
			t.Fatal("secret accepted as a public key")
		}
	}
}

func TestCompatibility(t *testing.T) {
	const model = "synology_r1000_723+"
	const version = "productversion=\"7.4.1\"\nbuildnumber=\"90080\"\nsmallfixnumber=\"2\""
	if _, err := target(model, version, "x86_64", "4.4.302+"); err != nil {
		t.Fatal(err)
	}
	for _, v := range [][4]string{
		{"synology_r1000nk_ds725+", version, "x86_64", "4.4.302+"},
		{model, version, "x86_64", "4.4.302"},
		{model, version, "aarch64", "4.4.302+"},
		{model, strings.Replace(version, "7.4.1", "7.5", 1), "x86_64", "4.4.302+"},
		{model, strings.Replace(version, "90080", "90070", 1), "x86_64", "4.4.302+"},
	} {
		if _, err := target(v[0], v[1], v[2], v[3]); err == nil {
			t.Fatal("incompatible target accepted")
		}
	}
	module, err := os.ReadFile("../../build/out/wireguard.ko")
	if err != nil {
		t.Fatal(err)
	}
	meta, err := modinfo(module)
	if err != nil || meta["vermagic"] != vermagic || meta["version"] != moduleVersion {
		t.Fatal("wrong module metadata")
	}
	if _, err = modinfo(module[:64]); err == nil {
		t.Fatal("truncated module accepted")
	}
	dir := t.TempDir()
	m := newManager(testStore(t), dir, module)
	if err = os.WriteFile(filepath.Join(dir, "wireguard.ko"), module[:200], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = m.loadModule(); err == nil {
		t.Fatal("modified module accepted")
	}
	m.platform = func() (string, error) { return "tested", nil }
	m.module = func() (bool, error) { return false, errors.New("missing dependency") }
	m.active = true
	if r := m.handle(Request{Action: "preflight"}); r.OK || r.Module || !strings.Contains(r.Error, "dependency") {
		t.Fatal("false module readiness")
	}
	m.ready = true
	m.tick(true, time.Now())
	m.platform = func() (string, error) { return "", errors.New("ABI changed") }
	m.tick(true, time.Now())
	if m.ready || m.lastError == "" {
		t.Fatal("DSM update did not invalidate compatibility")
	}
}

func testStore(t *testing.T) *store {
	t.Helper()
	dir := t.TempDir()
	s, err := openStore(filepath.Join(dir, "state"), filepath.Join(dir, "run"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEncryptedStorage(t *testing.T) {
	s := testStore(t)
	c, err := Parse(sampleProfile())
	if err != nil {
		t.Fatal(err)
	}
	p := &profile{Current: settings(c), Backups: []snapshot{{ID: "one", Settings: settings(c)}}}
	if err = s.save("wg0", p); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dir, "wg0.sealed")
	first, _ := os.ReadFile(file)
	if err = s.save("wg0", p); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(file)
	if bytes.Equal(first, second) || bytes.Contains(first, []byte(c.PrivateKey)) || bytes.Contains(first, []byte(c.Peers[0].PresharedKey)) {
		t.Fatal("secret or backup stored in clear, or nonce reused")
	}
	for _, path := range []string{file, filepath.Join(s.dir, "master.key")} {
		st, err := os.Stat(path)
		if err != nil || st.Mode().Perm() != 0600 {
			t.Fatal("unsafe key storage")
		}
	}
	restored, err := s.load("wg0")
	if err != nil || restored.Backups[0].Settings.Text != p.Current.Text {
		t.Fatal("restore failed")
	}
	if err = os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = s.load("wg0"); err == nil {
		t.Fatal("world-readable input accepted")
	}
	first[len(first)-1] ^= 1
	if err = atomicFile(file, first, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.load("wg0"); err == nil {
		t.Fatal("damaged profile accepted")
	}
	if err = os.Remove(filepath.Join(s.dir, "master.key")); err != nil {
		t.Fatal(err)
	}
	if _, err = openStore(s.dir, s.run); err == nil {
		t.Fatal("lost key silently replaced")
	}
}

func TestDSMAccess(t *testing.T) {
	session := &Session{Method: "POST", Header: "1", Host: "nas.test:5001", Origin: "https://nas.test:5001", HTTPS: true}
	if !session.SameOrigin() {
		t.Fatal("valid same-origin request denied")
	}
	for _, origin := range []string{"", "null", "http://nas.test:5001", "https://nas.test:5001.example.com", "https://nas.test:5001@foreign.test"} {
		session.Origin = origin
		if session.SameOrigin() {
			t.Error("bad origin accepted")
		}
	}
	session.Origin = "https://nas.test:5001"
	session.Header = ""
	if session.SameOrigin() {
		t.Error("request without custom header")
	}
	pending := map[string]approval{}
	req := Request{Action: "backup", Name: "wg0"}
	now := time.Now()
	session.Cookie = "id=mock-first"
	if stepUp(pending, "alice", session, req, now) {
		t.Fatal("first login accepted for backup")
	}
	session.Cookie += "; locale=en"
	if stepUp(pending, "alice", session, req, now) {
		t.Fatal("same login counted twice")
	}
	session.Cookie = "id=mock-second"
	if !stepUp(pending, "alice", session, req, now) || stepUp(pending, "alice", session, req, now) {
		t.Fatal("second login should approve exactly once")
	}
	session.Cookie = "id=mock-third"
	if stepUp(pending, "alice", session, req, now.Add(6*time.Minute)) {
		t.Fatal("stale approval reused")
	}
	if Decode(strings.NewReader(`{"action":"up","command":"false"}`), &Request{}) == nil {
		t.Fatal("unknown request field accepted")
	}
}

func TestOnlyNewAuthenticatedUpdates(t *testing.T) {
	pk, sk, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pk)
	if err != nil {
		t.Fatal(err)
	}
	trust := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	ko := []byte("lab module")
	payload := []byte("lab executable")
	head := []byte(fmt.Sprintf("SynoWG-v1 r1000 1.0.1-0002 %x %x\n", sha256.Sum256(ko), sha256.Sum256(payload)))
	bundle := append(append(head, ed25519.Sign(sk, head)...), payload...)
	if _, got, err := verifyUpdate(bundle, trust, ko, "1.0.0-0001"); err != nil || !bytes.Equal(payload, got) {
		t.Fatal("valid update rejected")
	}
	for _, highest := range []string{"1.0.1-0002", "2.0.0-0001"} {
		if _, _, err = verifyUpdate(bundle, trust, ko, highest); err == nil {
			t.Fatal("downgrade or replay accepted")
		}
	}
	if _, _, err = verifyUpdate(bundle, trust, []byte("another module"), "1.0.0-0001"); err == nil {
		t.Fatal("module mismatch accepted")
	}
	if _, _, err = verifyUpdate(bundle, releaseKey, ko, "1.0.0-0001"); err == nil {
		t.Fatal("foreign signing key accepted")
	}
	bundle[len(bundle)-1] ^= 1
	if _, _, err = verifyUpdate(bundle, trust, ko, "1.0.0-0001"); err == nil {
		t.Fatal("modified content accepted")
	}
}
