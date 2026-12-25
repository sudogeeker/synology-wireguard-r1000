package synowg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const authenticateCGI = "/usr/syno/synoman/webman/modules/authenticate.cgi"

type Session struct {
	Cookie string
	Remote string
	Server string
	Port   string
	Host   string
	Agent  string
	Origin string
	HTTPS  bool
	Header string
	Method string
}

func CGISession() *Session {
	return &Session{
		Cookie: os.Getenv("HTTP_COOKIE"), Remote: os.Getenv("REMOTE_ADDR"),
		Server: os.Getenv("SERVER_ADDR"), Port: os.Getenv("SERVER_PORT"), Host: os.Getenv("HTTP_HOST"),
		Agent: os.Getenv("HTTP_USER_AGENT"), Origin: os.Getenv("HTTP_ORIGIN"),
		HTTPS:  os.Getenv("HTTPS") == "on" || os.Getenv("REQUEST_SCHEME") == "https",
		Header: os.Getenv("HTTP_X_SYNOWG"), Method: os.Getenv("REQUEST_METHOD"),
	}
}

func (s *Session) SameOrigin() bool {
	if s == nil || s.Method != "POST" || s.Header != "1" || s.Host == "" {
		return false
	}
	origin, err := url.Parse(s.Origin)
	if err != nil || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	scheme := "http"
	if s.HTTPS {
		scheme = "https"
	}
	return origin.Scheme == scheme && strings.EqualFold(origin.Host, s.Host)
}

func (s *Session) env() ([]string, error) {
	if s == nil || s.Cookie == "" || len(s.Cookie) > 8192 || len(s.Agent) > 1024 || len(s.Host) > 255 ||
		strings.ContainsAny(s.Cookie+s.Agent+s.Host, "\r\n\x00") {
		return nil, errors.New("invalid DSM request")
	}
	if ip, err := netip.ParseAddr(s.Remote); err != nil || ip.Zone() != "" {
		return nil, errors.New("invalid remote address")
	}
	if _, err := netip.ParseAddr(s.Server); err != nil {
		return nil, errors.New("invalid server address")
	}
	if _, err := number(s.Port, 1, 65535); err != nil {
		return nil, errors.New("invalid port")
	}
	scheme, tls := "http", "off"
	if s.HTTPS {
		scheme, tls = "https", "on"
	}
	return []string{
		"PATH=" + systemPath, "LC_ALL=C", "REQUEST_METHOD=GET", "GATEWAY_INTERFACE=CGI/1.1",
		"HTTP_COOKIE=" + s.Cookie, "HTTP_USER_AGENT=" + s.Agent, "REMOTE_ADDR=" + s.Remote,
		"SERVER_ADDR=" + s.Server, "SERVER_PORT=" + s.Port, "HTTP_HOST=" + s.Host, "HTTPS=" + tls,
		"REQUEST_SCHEME=" + scheme, "SCRIPT_NAME=/webman/3rdparty/SynoWG/index.cgi",
	}, nil
}

func authenticate(s *Session, cred *syscall.Credential, bin string) (string, error) {
	deny := errors.New("DSM administrator session required")
	env, err := s.env()
	if err != nil {
		return "", deny
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	check := exec.CommandContext(ctx, authenticateCGI)
	check.Env = env
	if cred != nil {
		check.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
	}
	out, err := check.Output()
	user := strings.TrimSpace(string(out))
	if err != nil || user == "" || len(user) > 256 || strings.HasPrefix(user, "-") || strings.ContainsAny(user, "\x00\r\n") {
		return "", deny
	}
	// The SDK checker resolves the administrator group and this application's
	// effective DSM ACL. The helper uses its own root-controlled executable.
	remote, _ := netip.ParseAddr(s.Remote)
	privilege := exec.CommandContext(ctx, filepath.Join(bin, "synowg-app-priv"), user, remote.Unmap().String())
	privilege.Env = []string{"PATH=" + systemPath, "LC_ALL=C"}
	privilege.SysProcAttr = check.SysProcAttr
	if err = privilege.Run(); err != nil {
		return "", deny
	}
	return user, nil
}

// A package CGI checks DSM access even when the administrator has not installed the helper yet.
func AuthenticateCGI(s *Session) bool {
	path, err := os.Executable()
	if err != nil || os.Geteuid() == 0 {
		return false
	}
	_, err = authenticate(s, nil, filepath.Join(filepath.Dir(path), "..", "bin"))
	return err == nil
}

func account(user string) (uint32, bool) {
	text, err := commands("")(nil, "id", "-u", user)
	id, e := strconv.ParseUint(text, 10, 32)
	return uint32(id), err == nil && e == nil && id != 0
}

type approval struct {
	login     [32]byte
	operation [32]byte
	until     time.Time
}

func (s *Session) loginID() string {
	if s == nil {
		return ""
	}
	var value string
	cookies, err := http.ParseCookie(s.Cookie)
	if err != nil {
		return ""
	}
	for _, c := range cookies {
		if c.Name == "id" {
			if value != "" {
				return ""
			}
			value = c.Value
		}
	}
	return value
}

// Two independently DSM-authenticated logins by the same administrator, bound to one operation.
// No cookie, one-time password or credential is retained by the helper.
func stepUp(pending map[string]approval, user string, s *Session, req Request, now time.Time) bool {
	id := s.loginID()
	if id == "" {
		return false
	}
	login := sha256.Sum256([]byte(id))
	payload := sha256.Sum256(req.Update)
	op := sha256.Sum256([]byte(strings.Join([]string{req.Action, req.Name, req.Revision, req.ID, req.Confirm, hex.EncodeToString(payload[:])}, "\000")))
	last, ok := pending[user]
	if ok && last.operation == op && now.Before(last.until) {
		if last.login == login {
			return false
		}
		delete(pending, user)
		return true
	}
	pending[user] = approval{login: login, operation: op, until: now.Add(5 * time.Minute)}
	return false
}
