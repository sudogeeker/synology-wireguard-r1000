package synowg

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type envelope struct {
	Request Request
	Session *Session
}

// Reject unrelated fields before a request can authorize an action or enter the audit log.
func (r Request) valid() bool {
	if r.Name != "" && !validName(r.Name) || len(r.Config) > maxConfig || len(r.Target) > 64 ||
		len(r.Peer) > 44 || len(r.Token) > 24 || len(r.ID) > 40 || len(r.Confirm) > 6 || len(r.Update) > maxBundle {
		return false
	}
	if r.Revision != "" && (r.Name == "" || len(r.Revision) != 24 && !(r.Revision == "absent" && r.Action == "import")) {
		return false
	}
	switch r.Action {
	case "new", "import", "edit":
		r.Config, r.Target, r.Gateway = "", "", nil
	case "target":
		r.Target = ""
	case "gateway":
		r.Gateway = nil
	case "peer-set":
		r.Config = ""
	case "peer-remove", "peer-clear-psk":
		r.Peer = ""
	case "up", "restart":
		r.Token = ""
	case "restore":
		r.ID = ""
	case "remove", "revoke":
		r.Confirm = ""
	case "upgrade":
		r.Update = nil
	case "status", "doctor", "logs", "preflight", "package-start", "package-stop", "helper-rollback",
		"preview", "down", "test", "confirm", "cancel", "enable", "disable", "export", "backup", "rollback", "endpoint":
	default:
		return false
	}
	return r.Config == "" && r.Target == "" && r.Gateway == nil && r.Peer == "" &&
		r.Token == "" && r.ID == "" && r.Confirm == "" && r.Update == nil
}

func peerCredentials(conn *net.UnixConn) (*syscall.Ucred, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil, err
	}
	var cred *syscall.Ucred
	var inner error
	err = raw.Control(func(fd uintptr) {
		cred, inner = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	return cred, errors.Join(err, inner)
}

func Call(req Request, s *Session) (Reply, error) {
	var reply Reply
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: controlPath, Net: "unix"})
	if err != nil {
		return reply, err
	}
	defer conn.Close()
	cred, err := peerCredentials(conn)
	if err != nil || cred.Uid != 0 {
		return reply, errors.New("untrusted local service")
	}
	_ = conn.SetDeadline(time.Now().Add(90 * time.Second))
	if err = json.NewEncoder(conn).Encode(envelope{Request: req, Session: s}); err != nil {
		return reply, err
	}
	if err = conn.CloseWrite(); err != nil {
		return reply, err
	}
	err = json.NewDecoder(io.LimitReader(conn, 12<<20)).Decode(&reply)
	return reply, err
}

func Decode(r io.Reader, target any) error {
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.New("invalid request")
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return errors.New("unexpected request data")
	}
	return nil
}

type server struct {
	mu        sync.Mutex
	inst      Installation
	m         *manager
	approvals map[string]approval
	active    func() bool
	exit      chan int
	closing   bool
	stopped   bool
}

func packageActive() bool {
	if !exists("/var/packages/SynoWG/target") {
		return false
	}
	return systemctl("is-active", "--quiet", "pkgctl-SynoWG.service") == nil
}

// The stop hook can arrive while systemd still reports an active unit. A subsequent
// start merely clears that latch. The DSM unit must independently be active.
func (s *server) running() bool {
	if !s.active() {
		s.stopped = false
		return false
	}
	return !s.stopped
}

func (s *server) transact(cred *syscall.Ucred, in envelope) (Reply, int) {
	denied := Reply{Error: "access denied", Code: "FORBIDDEN"}
	req := in.Request
	if !req.valid() {
		return Reply{Error: "invalid local request"}, 0
	}
	uid := cred.Uid
	if uid != 0 {
		pkg, pkgOK := account("SynoWG")
		if pkgOK && uid == pkg && (req.Action == "package-stop" || req.Action == "package-start") && in.Session == nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.closing {
				return Reply{Error: "helper restarting"}, 0
			}
			s.stopped = req.Action == "package-stop"
			if !s.stopped {
				return Reply{OK: true}, 0
			}
			if err := s.m.stopAll(); err != nil {
				return Reply{Error: err.Error()}, 0
			}
			s.m.active = false
			return Reply{OK: true}, 0
		}
		web, webOK := account("http")
		if !(pkgOK && uid == pkg || webOK && uid == web) || !in.Session.SameOrigin() {
			return denied, 0
		}
	} else if in.Session != nil {
		return denied, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return Reply{Error: "helper restarting"}, 0
	}
	if uid != 0 {
		// Validate the live DSM session after any wait for a prior transaction.
		user, err := authenticate(in.Session, &syscall.Credential{Uid: uid, Gid: cred.Gid}, s.m.bin)
		if err != nil {
			return denied, 0
		}
		switch req.Action {
		case "backup", "restore", "upgrade", "helper-rollback", "revoke", "remove":
			if !stepUp(s.approvals, user, in.Session, req, time.Now()) {
				return Reply{Code: "LOGIN_AGAIN", Error: "sign in again to DSM and repeat within five minutes"}, 0
			}
		}
	}
	active := s.running()
	if active != s.m.active {
		s.m.tick(active, time.Now())
	}
	switch req.Action {
	case "revoke":
		if req.Confirm != "REVOKE" && req.Confirm != "PURGE" {
			return Reply{Error: "explicit REVOKE or PURGE confirmation required"}, 0
		}
		if err := verifyRemoval(); err != nil {
			return Reply{Error: err.Error()}, 0
		}
		if err := verifyNoManualTunnels(); err != nil {
			return Reply{Error: err.Error()}, 0
		}
		if err := s.m.stopAll(); err != nil {
			return Reply{Error: err.Error()}, 0
		}
		if err := s.m.unloadOwned(); err != nil {
			return Reply{Error: err.Error()}, 0
		}
		s.closing = true
		if req.Confirm == "PURGE" {
			return Reply{OK: true}, purgeExit
		}
		return Reply{OK: true}, revokeExit
	case "upgrade", "helper-rollback":
		if !active {
			return Reply{Error: "start the package before updating"}, 0
		}
		if err := s.inst.stageUpdate(req); err != nil {
			return Reply{Error: err.Error()}, 0
		}
		next, err := readReleases()
		if err != nil {
			return Reply{Error: err.Error()}, 0
		}
		s.closing = true
		return Reply{OK: true, ID: next.Pending}, upgradeExit
	case "status":
		reply := s.m.handle(req)
		if state, err := readReleases(); err == nil {
			reply.FailedRelease = state.Failed
			reply.PreviousRelease = state.Previous
		}
		return reply, 0
	default:
		return s.m.handle(req), 0
	}
}

func (s *server) connection(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(90 * time.Second))
	cred, err := peerCredentials(conn)
	if err != nil {
		return
	}
	if cred.Uid != 0 {
		pkg, pkgOK := account("SynoWG")
		web, webOK := account("http")
		if !(pkgOK && cred.Uid == pkg || webOK && cred.Uid == web) {
			return
		}
	}
	var in envelope
	if Decode(io.LimitReader(conn, 24<<20), &in) != nil {
		return
	}
	reply, exit := s.transact(cred, in)
	reply.Version = s.inst.Version
	_ = json.NewEncoder(conn).Encode(reply)
	if exit != 0 {
		s.exit <- exit
	}
}

func (s *server) listen(listener *net.UnixListener) {
	pending := make(chan struct{}, 6)
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			return
		}
		select {
		case pending <- struct{}{}:
			go func() {
				defer func() { <-pending }()
				s.connection(conn)
			}()
		default:
			_ = conn.Close()
		}
	}
}

func (i Installation) Serve() (int, error) {
	if err := verifiedSelf(); err != nil {
		return 1, err
	}
	dir := installDir + "/" + i.Version
	path, _ := os.Executable()
	if path != dir+"/synowg" {
		return 1, errors.New("untrusted helper path")
	}
	if err := i.verify(dir); err != nil {
		return 1, err
	}
	state, err := readReleases()
	if err != nil {
		return 1, err
	}
	storage, err := runtimeStorage()
	if err != nil {
		return 1, err
	}
	storage.grant = state.Grant
	if err = os.Chmod(runtimeDir, 0755); err != nil {
		return 1, err
	}
	lock, err := os.OpenFile(filepath.Join(storage.run, "worker.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return 1, err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return 1, errors.New("another helper is running")
	}
	m := newManager(storage, dir, i.ko())
	if state.Pending != "" {
		if state.Pending != i.Version {
			return 1, errors.New("pending version mismatch")
		}
		if err = m.checked(); err != nil {
			return 1, err
		}
	} else if state.Active != i.Version {
		return 1, errors.New("inactive helper version")
	}
	s := &server{inst: i, m: m, active: packageActive, approvals: map[string]approval{}, exit: make(chan int, 1)}
	if err = removeFile(controlPath); err != nil {
		return 1, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: controlPath, Net: "unix"})
	if err != nil {
		return 1, err
	}
	defer listener.Close()
	if err = os.Chmod(controlPath, 0666); err != nil {
		return 1, err
	}
	ready := os.NewFile(3, "supervisor")
	if _, err = ready.WriteString("ready\n"); err != nil {
		return 1, err
	}
	_ = ready.Close()
	// A worker cannot accept requests until the supervisor has durably switched
	// the active version. Clients must never observe an uncommitted update.
	commit := os.NewFile(4, "activation")
	line, err := bufio.NewReader(commit).ReadString('\n')
	_ = commit.Close()
	if err != nil || line != "commit\n" {
		return 1, errors.New("helper activation not committed")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	go s.listen(listener)
	for {
		select {
		case code := <-s.exit:
			return code, nil
		case <-ctx.Done():
			s.mu.Lock()
			s.closing = true
			err = m.stopAll()
			s.mu.Unlock()
			return 0, err
		case now := <-ticker.C:
			s.mu.Lock()
			if !s.closing {
				m.tick(s.running(), now)
			}
			s.mu.Unlock()
		}
	}
}

// The originally authorized supervisor accepts a new worker only after its startup checks.
func superviseOnce(r *releases) (int, error) {
	version := r.Active
	if r.Pending != "" {
		version = r.Pending
	}
	dir := installDir + "/" + version
	if err := rootDirectory(dir); err != nil || !trustedFile(dir+"/synowg") {
		return 1, errors.New("untrusted worker executable")
	}
	activation, commit, err := os.Pipe()
	if err != nil {
		return 1, err
	}
	defer activation.Close()
	defer commit.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		return 1, err
	}
	defer reader.Close()
	child := exec.Command(dir+"/synowg", "serve")
	child.Env = []string{"PATH=" + systemPath}
	child.ExtraFiles = []*os.File{writer, activation}
	child.Stderr = os.Stderr
	child.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	err = child.Start()
	_ = writer.Close()
	_ = activation.Close()
	if err != nil {
		return 1, err
	}
	_ = reader.SetReadDeadline(time.Now().Add(60 * time.Second))
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil || line != "ready\n" {
		_ = child.Process.Kill()
		_ = child.Wait()
		return 1, errors.New("helper startup check failed")
	}
	next := *r
	if r.Pending != "" {
		next.Active, next.Previous, next.Pending = version, r.Active, ""
		next.Failed = ""
		if releaseNumber(version) > releaseNumber(r.Highest) {
			next.Highest = version
		}
		if err = useVersion(version); err == nil {
			err = next.save()
		}
		if err != nil {
			_ = child.Process.Kill()
			_ = child.Wait()
			return 1, err
		}
	}
	if _, err = commit.WriteString("commit\n"); err != nil {
		_ = child.Process.Kill()
		_ = child.Wait()
		return 1, err
	}
	*r = next
	err = child.Wait()
	if child.ProcessState == nil {
		return 1, err
	}
	return child.ProcessState.ExitCode(), err
}

func Supervise() error {
	if err := verifiedSelf(); err != nil {
		return err
	}
	if path, _ := os.Executable(); path != anchor {
		return errors.New("unexpected service binary")
	}
	for {
		r, err := readReleases()
		if err != nil {
			return err
		}
		code, err := superviseOnce(&r)
		if r.Pending != "" {
			if r.Pending != r.Previous {
				_ = os.RemoveAll(installDir + "/" + r.Pending)
			}
			r.Failed, r.Pending = r.Pending, ""
			if e := useVersion(r.Active); e != nil {
				return e
			}
			if e := r.save(); e != nil {
				return e
			}
			continue
		}
		switch code {
		case upgradeExit:
			continue
		case purgeExit, revokeExit:
			return revoke(code == purgeExit)
		default:
			return err
		}
	}
}
