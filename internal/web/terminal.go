package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"ai-factorio/internal/config"
)

// The terminal of the page (D67): ttyd shows a tmux session in the browser. ttyd listens only on a Unix socket
// in a private folder, so the one way in is /terminal/ of this server, behind the login. tmux keeps the session
// when the page, ttyd or this server ends.

const terminalPath = "/terminal"

// shellCmd puts the folder of this binary on PATH after the login shell read its profile: a profile can
// replace PATH, so tmux cannot set it.
const shellCmd = `exec "$SHELL" -lc 'exec env PATH="$AI_FACTORIO_BIN:$PATH" "$SHELL"'`

// startTerminal keeps ttyd running until ctx ends. The returned channel closes when ttyd is gone.
func startTerminal(ctx context.Context, store, exe string) (http.Handler, <-chan struct{}, error) {
	var bin [2]string
	for i, name := range []string{"ttyd", "tmux"} {
		p, err := exec.LookPath(name)
		if err != nil {
			return nil, nil, fmt.Errorf("web --terminal needs %s: install it (macOS: brew install ttyd tmux)", name)
		}
		bin[i] = p
	}
	store, err := filepath.Abs(store)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "factory-tty-") // mode 0700
	if err != nil {
		return nil, nil, err
	}
	sock := filepath.Join(dir, "ttyd.sock") // ttyd knows a socket by this ending
	args := ttydArgs(bin[1], sock, store, exe)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer os.RemoveAll(dir)
		for ctx.Err() == nil {
			_ = os.Remove(sock) // of a ttyd that died
			cmd := exec.CommandContext(ctx, bin[0], args...)
			cmd.Stderr = os.Stderr
			cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
			cmd.WaitDelay = 3 * time.Second
			err := cmd.Run()
			if ctx.Err() != nil {
				return
			}
			fmt.Fprintln(os.Stderr, "factory web: ttyd ended, starting it again:", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}()
	return terminalProxy(sock), done, nil
}

// ttydArgs: one tmux session per store, in the factory folder, where a plain `factory explore` finds the store.
func ttydArgs(tmux, sock, store, exe string) []string {
	cwd := config.Root
	if _, err := os.Stat(cwd); err != nil { // a binary built on another machine
		cwd = filepath.Dir(exe)
	}
	return []string{
		"--writable", "--interface", sock, "--base-path", terminalPath, "--debug", "3", // errors and warnings
		"-t", "disableLeaveAlert=true",
		"-t", "macOptionClickForcesSelection=true", // tmux has the mouse: Option (Shift elsewhere) selects text
		tmux, "-L", "ai-factorio", "new-session", "-A", "-s", sessionName(store), "-c", cwd,
		"-e", "AI_FACTORIO_STORE=" + store,
		"-e", "AI_FACTORIO_BIN=" + filepath.Dir(exe), shellCmd,
		";", "set-option", "mouse", "on", // the wheel scrolls back
		";", "set-option", "default-command", shellCmd, // of a new tmux window
	}
}

var notPlain = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// sessionName is readable and has no character that tmux refuses.
func sessionName(store string) string {
	return notPlain.ReplaceAllString(filepath.Base(store), "-") + "-" + storeKey(store)
}

// storeKey is a short name for a store folder.
func storeKey(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	sum := sha256.Sum256([]byte(dir))
	return hex.EncodeToString(sum[:4])
}

// terminalProxy passes requests, WebSocket included, to ttyd on its socket. The login stays here.
func terminalProxy(sock string) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: "ttyd"})
			r.Out.Header.Del("Cookie")
			r.Out.Header.Del("X-Factory-Token")
		},
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "the terminal is not ready: close this window and open it again", http.StatusBadGateway)
		},
	}
}
