package synowg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// This short-lived local channel is separate from the helper's control socket.
// Its only message is a stage number and a signed 16-bit result. The reader
// prints its own labels, never a string provided by a Web request or a process.
const webCheckPath = "/run/synowg-web-check.sock"

type WebStage byte

const (
	WebEntered WebStage = iota + 1
	WebCGIError
	webRoot
	webExecutable
	webCookie
	webAgent
	webHost
	webRemote
	webServer
	webPort
	webDSMExec
	webDSMExit
	webDSMEmpty
	webDSMOutput
	webAccount
	webNotAdmin
	webACLExec
	webACLExit
	webACLQuery
	webACLDenied
	WebHome
	WebOrigin
	WebHelper
	WebStatus
	webToken
	WebChallenge
)

var webLabels = [...]string{
	WebEntered:    "cgi_enter",
	WebCGIError:   "cgi_io",
	webRoot:       "uid_root",
	webExecutable: "cgi_path",
	webCookie:     "env_cookie",
	webAgent:      "env_agent",
	webHost:       "env_host",
	webRemote:     "env_remote",
	webServer:     "env_server",
	webPort:       "env_port",
	webDSMExec:    "dsm_exec",
	webDSMExit:    "dsm_exit",
	webDSMEmpty:   "dsm_empty",
	webDSMOutput:  "dsm_output",
	webAccount:    "account_lookup",
	webNotAdmin:   "not_admin",
	webACLExec:    "acl_exec",
	webACLExit:    "acl_exit",
	webACLQuery:   "acl_query",
	webACLDenied:  "acl_denied",
	WebHome:       "home",
	WebOrigin:     "origin",
	WebHelper:     "helper",
	WebStatus:     "status",
	webToken:      "env_token",
	WebChallenge:  "challenge",
}

// Report is best-effort. A missing or busy observer cannot affect authorization.
func (stage WebStage) Report(result int) {
	if _, err := os.Lstat(webCheckPath); err != nil {
		return
	}
	conn, err := net.DialTimeout("unix", webCheckPath, 100*time.Millisecond)
	if err != nil {
		return
	}
	defer conn.Close()
	sock := conn.(*net.UnixConn)
	cred, err := peerCredentials(sock)
	if err != nil || cred.Uid != 0 {
		return
	}
	_ = sock.SetDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := sock.Write([]byte{byte(stage), byte(result >> 8), byte(result)}); err != nil {
		return
	}
	// Keep this process alive while the observer checks /proc/<pid>/exe.
	_ = sock.CloseWrite()
	var end [1]byte
	_, _ = sock.Read(end[:])
}

func readWebEvent(conn *net.UnixConn, permitted map[uint32]bool, cgi os.FileInfo) (WebStage, int) {
	defer conn.Close()
	cred, err := peerCredentials(conn)
	if err != nil || cred.Pid <= 0 || !permitted[cred.Uid] {
		return 0, 1
	}
	exe, err := os.Stat(fmt.Sprintf("/proc/%d/exe", cred.Pid))
	if err != nil || !os.SameFile(exe, cgi) {
		return 0, 2
	}
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	var data [4]byte
	n, err := io.ReadFull(conn, data[:])
	if err != io.ErrUnexpectedEOF || n != 3 || data[0] == 0 || int(data[0]) >= len(webLabels) {
		return 0, 3
	}
	return WebStage(data[0]), int(int16(data[1])<<8 | int16(data[2]))
}

// WatchWeb runs only in the foreground on explicit administrator request.
// No requests are sent to DSM and this socket never accepts a management action.
func WatchWeb() error {
	if err := verifiedSelf(); err != nil {
		return err
	}
	cgi, err := os.Lstat("/var/packages/SynoWG/target/ui/index.cgi")
	if err != nil || !cgi.Mode().IsRegular() {
		return errors.New("installed SynoWG CGI unavailable")
	}
	permitted := map[uint32]bool{0: true}
	for _, name := range []string{"http", "system", "SynoWG"} {
		if uid, ok := account(name); ok {
			permitted[uid] = true
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGHUP, syscall.SIGTERM)
	defer stop()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: webCheckPath, Net: "unix"})
	if err != nil {
		return errors.New("cannot start a second web-check or bind its socket")
	}
	defer listener.Close()
	cancel := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer cancel()
	// Send-only access. SO_PEERCRED checks both ends before exchanging any bytes.
	if os.Chmod(webCheckPath, 0622) != nil {
		return errors.New("cannot prepare local web-check")
	}
	until := time.Now().Add(90 * time.Second)
	if err = listener.SetDeadline(until); err != nil {
		return errors.New("cannot limit web-check duration")
	}
	fmt.Println("SynoWG web-check ready，請在 90 秒內從已登入的 DSM 管理員桌面開啟 SynoWG。")
	entered, home := false, false
	unverified := 0
	for time.Now().Before(until) {
		conn, err := listener.AcceptUnix()
		if err != nil {
			break
		}
		stage, result := readWebEvent(conn, permitted, cgi)
		if stage == 0 {
			unverified = result
			continue
		}
		if stage == WebEntered && entered {
			continue
		}
		fmt.Printf("SynoWG stage=%s result=%d\n", webLabels[stage], result)
		switch stage {
		case WebEntered:
			entered = true
		case WebChallenge:
			home = false
		case WebHome:
			home = result == 200
		case WebStatus:
			if entered && home && result == 200 {
				return nil
			}
		default:
			return errors.New("web-check stopped at the reported stage")
		}
	}
	if !entered {
		if unverified != 0 {
			fmt.Printf("SynoWG stage=observer_source result=%d\n", unverified)
		}
		fmt.Println("SynoWG stage=cgi_enter result=0")
	}
	return errors.New("web-check ended without observing the homepage and status")
}
