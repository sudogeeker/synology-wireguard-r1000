package synowg

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestWebEnvironment(t *testing.T) {
	// DSM may omit HTTP_HOST on a homepage GET. A POST still needs it for origin checks.
	base := Session{Cookie: "id=synthetic", Remote: "192.0.2.5", Server: "192.0.2.1", Port: "5001", Method: "GET"}
	if _, failure := base.env(); failure != nil {
		t.Fatal("valid CGI environment refused")
	}
	cases := []struct {
		set   func(*Session)
		stage WebStage
		code  int
	}{
		{func(s *Session) { s.Cookie = "" }, webCookie, 1},
		{func(s *Session) { s.Cookie += "\n" }, webCookie, 2},
		{func(s *Session) { s.SynoToken = "joined,header" }, webToken, 2},
		{func(s *Session) { s.SynoToken = "first\r\nother" }, webToken, 2},
		{func(s *Session) { s.SynoToken = "bad\x00field" }, webToken, 2},
		{func(s *Session) { s.SynoToken = "bad&field=yes" }, webToken, 2},
		{func(s *Session) { s.SynoToken = strings.Repeat("x", 513) }, webToken, 2},
		{func(s *Session) { s.Agent = "bad\r" }, webAgent, 2},
		{func(s *Session) { s.Host = "bad\x00" }, webHost, 2},
		{func(s *Session) { s.Remote = "" }, webRemote, 1},
		{func(s *Session) { s.Remote = "fe80::1%eth0" }, webRemote, 2},
		{func(s *Session) { s.Server = "" }, webServer, 1},
		{func(s *Session) { s.Server = "invalid" }, webServer, 2},
		{func(s *Session) { s.Port = "" }, webPort, 1},
		{func(s *Session) { s.Port = "65536" }, webPort, 2},
	}
	for _, tc := range cases {
		s := base
		tc.set(&s)
		env, failure := s.env()
		if env != nil || failure == nil || failure.stage != tc.stage || failure.code != tc.code {
			t.Fatalf("incorrect diagnostic for %s / %d", webLabels[tc.stage], tc.code)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if f := commandFailure(ctx, errors.New("private error"), webDSMExec, webDSMExit); f.stage != webDSMExec || f.code != int(syscall.ETIMEDOUT) {
		t.Fatal("timeout misclassified")
	}
}

func TestDSMTokenTransport(t *testing.T) {
	t.Setenv("HTTP_COOKIE", "id=synthetic")
	t.Setenv("REMOTE_ADDR", "192.0.2.5")
	t.Setenv("SERVER_ADDR", "192.0.2.1")
	t.Setenv("SERVER_PORT", "5001")
	t.Setenv("HTTP_X_SYNO_TOKEN", "fixture+/=._-")
	t.Setenv("QUERY_STRING", "unexpected=1&SynoToken=ignored")
	s := CGISession()
	env, failure := s.env()
	if failure != nil || !slices.Contains(env, "HTTP_X_SYNO_TOKEN=fixture+/=._-") ||
		!slices.Contains(env, "QUERY_STRING=SynoToken=fixture%2B%2F%3D._-") {
		t.Fatal("DSM child did not receive the encoded token")
	}
	if strings.Contains(strings.Join(env, "\n"), "ignored") {
		t.Fatal("caller query forwarded to DSM")
	}
	s.SynoToken = ""
	env, failure = s.env()
	if failure != nil || strings.Contains(strings.Join(env, "\n"), "QUERY_STRING=") {
		t.Fatal("DSM query constructed without a token")
	}
}

func TestWebEventProtocol(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	self, err := os.Stat("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		exe     os.FileInfo
		data    []byte
		allowed bool
		stage   WebStage
		code    int
	}{
		{self, []byte{byte(webACLExec), 0, 2}, true, webACLExec, 2},
		{self, []byte{byte(webDSMExit), 255, 255}, true, webDSMExit, -1},
		{self, []byte{byte(WebStatus), 0, 200}, false, 0, 1},
		{other, []byte{byte(WebStatus), 0, 200}, true, 0, 2},
		{self, []byte{byte(WebHome), 0}, true, 0, 3},
		{self, []byte{byte(WebHome), 0, 200, 1}, true, 0, 3},
		{self, []byte{255, 0, 0}, true, 0, 3},
		{self, []byte("not a diagnostic"), true, 0, 3},
	} {
		client, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Write(tc.data)
		client.Close()
		if err != nil {
			t.Fatal(err)
		}
		conn, err := listener.AcceptUnix()
		if err != nil {
			t.Fatal(err)
		}
		stage, code := readWebEvent(conn, map[uint32]bool{uint32(os.Geteuid()): tc.allowed}, tc.exe)
		if stage != tc.stage || code != tc.code {
			t.Fatalf("unexpected local event %d / %d", stage, code)
		}
	}
}
