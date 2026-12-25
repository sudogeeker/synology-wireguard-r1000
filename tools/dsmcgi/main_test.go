package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	wg "github.com/sudogeeker/synology-wireguard-r1000/internal/synowg"
	"github.com/sudogeeker/synology-wireguard-r1000/ui"
)

func TestBrowserChallengeHoldsBackInitialization(t *testing.T) {
	oldVersion, oldDigest := version, digest
	t.Cleanup(func() { version, digest = oldVersion, oldDigest })
	version, digest = "fixture-release", strings.Repeat("b", 64)
	h := new(handler)
	shell := httptest.NewRecorder()
	h.home(shell, wg.CGIChallenge, false)
	if h.completed != wg.WebChallenge {
		t.Fatal("unverified browser navigation counted as an administrator homepage")
	}
	body := shell.Body.String()
	for _, private := range []string{version, digest, "sudo /bin/sh", "./synowg authorize"} {
		if strings.Contains(body, private) {
			t.Fatal("sign-in shell includes bootstrap inputs")
		}
	}
	policy := shell.Header().Get("Content-Security-Policy")
	for _, source := range []string{ui.Messages, ui.Style, ui.App} {
		if !strings.Contains(policy, cspHash(source)) || !strings.Contains(body, source) {
			t.Fatal("CSP does not match the fixed browser assets")
		}
	}
	if strings.Contains(policy, "unsafe-inline") || strings.Contains(body, "index.cgi?asset=") {
		t.Fatal("challenge requires additional unverified asset requests or unchecked inline scripts")
	}
	home := httptest.NewRecorder()
	h.home(home, wg.CGIAdmin, true)
	var init map[string]string
	if h.completed != wg.WebHome || json.Unmarshal(home.Body.Bytes(), &init) != nil ||
		len(init) != 3 || init["version"] != version || init["digest"] != digest ||
		init["command"] != strings.ReplaceAll(ui.Authorize, "@DIGEST@", digest) {
		t.Fatal("authenticated browser initialization data mismatch")
	}
}
