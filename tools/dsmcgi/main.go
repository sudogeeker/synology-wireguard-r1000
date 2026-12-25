package main

import (
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	"net/http/cgi"
	"os"
	"strings"
	"syscall"

	wg "github.com/sudogeeker/synology-wireguard-r1000/internal/synowg"
	"github.com/sudogeeker/synology-wireguard-r1000/ui"
)

var version, digest string

func writeJSON(w http.ResponseWriter, r wg.Reply) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Code == "FORBIDDEN" {
		w.WriteHeader(http.StatusForbidden)
	}
	return json.NewEncoder(w).Encode(r)
}

// Each CGI process serves one request. Report a successful response only
// after cgi.Serve has also flushed its output to the dispatcher.
type handler struct {
	completed wg.WebStage
}

func (h *handler) serveAsset(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("asset")
	switch name {
	case "":
		name = "index.html"
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case "app.js", "i18n.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case "app.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	default:
		http.NotFound(w, r)
		return
	}
	data, err := ui.Assets.ReadFile(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	command := strings.ReplaceAll(ui.Authorize, "@DIGEST@", digest)
	page := strings.NewReplacer("@VERSION@", version, "@DIGEST@", digest,
		"@AUTHORIZE@", html.EscapeString(command)).Replace(string(data))
	if _, err = io.WriteString(w, page); err != nil {
		wg.WebCGIError.Report(2)
	} else if name == "index.html" {
		h.completed = wg.WebHome
	}
}

func decode(r *http.Request) (wg.Request, error) {
	var req wg.Request
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || r.ContentLength <= 0 {
		return req, errors.New("missing body")
	}
	switch kind {
	case "application/json":
		if r.ContentLength > 128<<10 {
			return req, errors.New("request too large")
		}
		if err = wg.Decode(io.LimitReader(r.Body, 128<<10), &req); err != nil || req.Update != nil || req.Action == "upgrade" {
			return req, errors.New("invalid request")
		}
	case "application/octet-stream":
		if r.ContentLength > 16<<20 {
			return req, errors.New("update too large")
		}
		req.Action = "upgrade"
		req.Update, err = io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil || int64(len(req.Update)) != r.ContentLength {
			return req, errors.New("incomplete update")
		}
	default:
		return req, errors.New("invalid request format")
	}
	return req, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	headers := w.Header()
	headers.Set("Cache-Control", "no-store")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Referrer-Policy", "same-origin")
	headers.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'self'; form-action 'none'; base-uri 'none'")
	s := wg.CGISession()
	if !wg.AuthenticateCGI(s) {
		http.Error(w, "DSM administrator session required", 403)
		return
	}
	if r.Method == http.MethodGet {
		h.serveAsset(w, r)
		return
	}
	if !s.SameOrigin() {
		wg.WebOrigin.Report(http.StatusForbidden)
		http.Error(w, "Forbidden", 403)
		return
	}
	req, err := decode(r)
	if err != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	reply, err := wg.Call(req, s)
	if err != nil {
		wg.WebHelper.Report(1)
		reply = wg.Reply{Code: "INITIALIZE", Version: version, OK: req.Action == "status"}
		if wg.Installed() {
			reply.Code = "HELPER_OFFLINE"
		}
		if reply.OK {
			reply.System, err = wg.PlatformIdentity()
			if err != nil {
				reply.LastError = err.Error()
			}
		} else {
			reply.Error = "Local administrator helper unavailable"
		}
	} else if reply.Code == "FORBIDDEN" {
		wg.WebHelper.Report(http.StatusForbidden)
	} else if req.Action == "status" {
		if reply.OK && reply.Installed {
			h.completed = wg.WebStatus
		} else {
			wg.WebHelper.Report(2)
		}
	}
	if writeJSON(w, reply) != nil {
		h.completed = 0
		wg.WebCGIError.Report(2)
	}
}

func main() {
	_ = os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin:/usr/syno/sbin:/usr/syno/bin")
	_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
	wg.WebEntered.Report(1)
	h := new(handler)
	if err := cgi.Serve(h); err != nil {
		wg.WebCGIError.Report(1)
		os.Exit(1)
	}
	if h.completed != 0 {
		h.completed.Report(http.StatusOK)
	}
}
