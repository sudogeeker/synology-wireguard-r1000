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
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const authenticateCGI = "/usr/syno/synoman/webman/modules/authenticate.cgi"

// DSM issues opaque tokens. Exclude control bytes, whitespace and joined headers.
var synoTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{1,512}$`)

type Session struct {
	Cookie    string
	SynoToken string `json:",omitempty"`
	Remote    string
	Server    string
	Port      string
	Host      string
	Agent     string
	Origin    string
	HTTPS     bool
	Header    string
	Method    string
}

func CGISession() *Session {
	return &Session{
		SynoToken: os.Getenv("HTTP_X_SYNO_TOKEN"),
		Cookie:    os.Getenv("HTTP_COOKIE"), Remote: os.Getenv("REMOTE_ADDR"),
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

// Keep all diagnostics independent of request data, account names and error text.
type authFailure struct {
	stage WebStage
	code  int
}

func (s *Session) env() ([]string, *authFailure) {
	if s == nil || s.Cookie == "" {
		return nil, &authFailure{webCookie, 1}
	}
	if len(s.Cookie) > 8192 || strings.ContainsAny(s.Cookie, "\r\n\x00") {
		return nil, &authFailure{webCookie, 2}
	}
	if len(s.Agent) > 1024 || strings.ContainsAny(s.Agent, "\r\n\x00") {
		return nil, &authFailure{webAgent, 2}
	}
	if len(s.Host) > 255 || strings.ContainsAny(s.Host, "\r\n\x00") {
		return nil, &authFailure{webHost, 2}
	}
	if ip, err := netip.ParseAddr(s.Remote); err != nil || ip.Zone() != "" {
		return nil, invalidField(webRemote, s.Remote)
	}
	if _, err := netip.ParseAddr(s.Server); err != nil {
		return nil, invalidField(webServer, s.Server)
	}
	if _, err := number(s.Port, 1, 65535); err != nil {
		return nil, invalidField(webPort, s.Port)
	}
	scheme, tls := "http", "off"
	if s.HTTPS {
		scheme, tls = "https", "on"
	}
	env := []string{
		"PATH=" + systemPath, "LC_ALL=C", "REQUEST_METHOD=GET", "GATEWAY_INTERFACE=CGI/1.1",
		"HTTP_COOKIE=" + s.Cookie, "HTTP_USER_AGENT=" + s.Agent, "REMOTE_ADDR=" + s.Remote,
		"SERVER_ADDR=" + s.Server, "SERVER_PORT=" + s.Port, "HTTP_HOST=" + s.Host, "HTTPS=" + tls,
		"REQUEST_SCHEME=" + scheme, "SCRIPT_NAME=/webman/3rdparty/SynoWG/index.cgi",
	}
	if s.SynoToken != "" {
		if !synoTokenPattern.MatchString(s.SynoToken) {
			return nil, &authFailure{webToken, 2}
		}
		// Only the local child sees this query. Never pass the browser's raw query.
		env = append(env, "HTTP_X_SYNO_TOKEN="+s.SynoToken,
			"QUERY_STRING=SynoToken="+url.QueryEscape(s.SynoToken))
	}
	return env, nil
}

func invalidField(stage WebStage, value string) *authFailure {
	if value == "" {
		return &authFailure{stage, 1}
	}
	return &authFailure{stage, 2}
}

func commandFailure(ctx context.Context, err error, launch, exit WebStage) *authFailure {
	if ctx.Err() != nil {
		return &authFailure{launch, int(syscall.ETIMEDOUT)}
	}
	var status *exec.ExitError
	if errors.As(err, &status) {
		return &authFailure{exit, status.ExitCode()}
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return &authFailure{launch, int(errno)}
	}
	return &authFailure{launch, -1}
}

func authenticate(s *Session, cred *syscall.Credential, bin string) (string, *authFailure) {
	env, failure := s.env()
	if failure != nil {
		return "", failure
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	check := exec.CommandContext(ctx, authenticateCGI)
	check.Env = env
	if cred != nil {
		check.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
	}
	var output strings.Builder
	check.Stdout = &output
	// Run discards stderr. Output would retain it on an ExitError.
	if err := check.Run(); err != nil {
		return "", commandFailure(ctx, err, webDSMExec, webDSMExit)
	}
	user := strings.TrimSpace(output.String())
	if user == "" {
		return "", &authFailure{webDSMEmpty, 0}
	}
	if len(user) > 256 || strings.HasPrefix(user, "-") || strings.ContainsAny(user, "\x00\r\n") {
		return "", &authFailure{webDSMOutput, 1}
	}
	// The SDK checker resolves the administrator group and this application's
	// effective DSM ACL. The helper uses its own root-controlled executable.
	remote, _ := netip.ParseAddr(s.Remote)
	privilege := exec.CommandContext(ctx, filepath.Join(bin, "synowg-app-priv"), user, remote.Unmap().String())
	privilege.Env = []string{"PATH=" + systemPath, "LC_ALL=C"}
	privilege.SysProcAttr = check.SysProcAttr
	if err := privilege.Run(); err != nil {
		failure := commandFailure(ctx, err, webACLExec, webACLExit)
		if failure.stage == webACLExit {
			// See the fixed exit codes in tools/synowg-app-priv.c.
			switch failure.code {
			case 1:
				failure.stage = webACLDenied
			case 2, 7, 8:
				failure.stage = webACLQuery
			case 3:
				failure.stage = webNotAdmin
			case 4, 5, 6:
				failure.stage = webAccount
			}
		}
		return "", failure
	}
	return user, nil
}

type CGIAccess int

const (
	CGIDenied CGIAccess = iota
	CGIChallenge
	CGIAdmin
)

// DSM can require a token that a top-level browser navigation cannot supply.
// The challenge is only a request to load the inert sign-in shell. Neither
// the authenticated bootstrap nor an API operation accepts it as a login.
func AuthenticateCGI(s *Session) CGIAccess {
	if os.Geteuid() == 0 {
		webRoot.Report(0)
		return CGIDenied
	}
	path, err := os.Executable()
	if err != nil {
		webExecutable.Report(1)
		return CGIDenied
	}
	_, failure := authenticate(s, nil, filepath.Join(filepath.Dir(path), "..", "bin"))
	if failure != nil {
		if failure.stage == webDSMExit && failure.code == 7 && s.Method == "GET" && s.SynoToken == "" && s.Header == "" {
			return CGIChallenge
		}
		failure.stage.Report(failure.code)
		return CGIDenied
	}
	return CGIAdmin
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
