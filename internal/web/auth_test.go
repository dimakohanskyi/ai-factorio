package web

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadsNeedLogin(t *testing.T) {
	s := newServer(t)
	s.Terminal = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "shell") })
	for _, path := range []string{"/api/changes", "/api/runs", "/api/stream", "/api/session", "/api/nothing", "/terminal/", "/terminal/ws"} {
		for name, hdr := range map[string]map[string]string{
			"no cookie":    {"Cookie": ""},
			"wrong cookie": {"Cookie": s.cookieName() + "=nope"},
			"empty cookie": {"Cookie": s.cookieName() + "="},
			"wrong token":  {"Cookie": "", "X-Factory-Token": "nope"},
		} {
			if w := do(t, s, "GET", path, hdr); w.Code != http.StatusUnauthorized {
				t.Errorf("GET %s, %s: got %d, want 401", path, name, w.Code)
			}
		}
	}
	if w := do(t, s, "GET", "/api/changes", map[string]string{"Cookie": "", "X-Factory-Token": "secret"}); w.Code != 200 {
		t.Errorf("read with the token: %d", w.Code)
	}
	if w := do(t, s, "GET", "/terminal/", nil); w.Body.String() != "shell" {
		t.Errorf("terminal after login: %d %s", w.Code, w.Body)
	}
	// the cookie alone changes nothing: the browser sends it by itself
	if w := do(t, s, "POST", "/api/start", nil); w.Code != http.StatusForbidden {
		t.Errorf("POST with only the cookie: got %d, want 403", w.Code)
	}
}

func TestLogin(t *testing.T) {
	s := newServer(t)
	login := func(body string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(body))
		req.Host = "127.0.0.1:7070"
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		return w
	}
	for _, body := range []string{`{"token":"nope"}`, `{"token":""}`, `{}`} {
		if w := login(body, nil); w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
			t.Errorf("%s: got %d, want 401 and no cookie", body, w.Code)
		}
	}
	if w := login(`{"token":"secret"}`, map[string]string{"Origin": "http://evil.example"}); w.Code != http.StatusForbidden {
		t.Errorf("foreign Origin: got %d, want 403", w.Code)
	}
	w := login(`{"token":"secret"}`, map[string]string{"X-Forwarded-Proto": "https"})
	cs := w.Result().Cookies()
	if w.Code != http.StatusNoContent || len(cs) != 1 {
		t.Fatalf("login: %d %v", w.Code, cs)
	}
	c := cs[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || strings.Contains(c.Value, "secret") {
		t.Errorf("cookie: %+v", c)
	}
	if w := do(t, s, "GET", "/api/session", map[string]string{"Cookie": c.Name + "=" + c.Value}); w.Code != 200 || !strings.Contains(w.Body.String(), `"terminal":false`) {
		t.Errorf("session: %d %s", w.Code, w.Body)
	}
	if c := login(`{"token":"secret"}`, nil).Result().Cookies()[0]; c.Secure {
		t.Error("Secure on plain http: the browser would drop the cookie")
	}
}

func TestTakeToken(t *testing.T) {
	const long = "a-token-of-the-server-that-is-long"
	t.Setenv("AI_FACTORIO_WEB_TOKEN", long)
	if got, given, err := takeToken(); got != long || !given || err != nil {
		t.Errorf("given: %q %v %v", got, given, err)
	}
	if v, ok := os.LookupEnv("AI_FACTORIO_WEB_TOKEN"); ok {
		t.Errorf("the token stays in the environment of child processes: %q", v)
	}
	if got, given, err := takeToken(); len(got) != 32 || given || err != nil {
		t.Errorf("random: %q %v %v", got, given, err)
	}
	t.Setenv("AI_FACTORIO_WEB_TOKEN", "short")
	if _, _, err := takeToken(); err == nil {
		t.Error("a short token must fail")
	}
}

func TestPublicHost(t *testing.T) {
	s := newServer(t)
	get := func(host string) int { return do(t, s, "GET", "/api/changes", map[string]string{"Host": host}).Code }
	if c := get("factory.example.com"); c != http.StatusForbidden {
		t.Errorf("no --host: got %d, want 403", c)
	}
	s.Host = "factory.example.com"
	for host, want := range map[string]int{
		"factory.example.com": 200, "Factory.Example.com:443": 200, "127.0.0.1:7070": 200,
		"evil.example": 403, "factory.example.com.evil.example": 403,
	} {
		if c := get(host); c != want {
			t.Errorf("Host %s: got %d, want %d", host, c, want)
		}
	}
}

func TestTerminalOff(t *testing.T) {
	if w := do(t, newServer(t), "GET", "/terminal/", nil); w.Code != http.StatusNotFound {
		t.Errorf("terminal off: got %d, want 404", w.Code)
	}
}

// A fake ttyd on a Unix socket: it accepts the WebSocket and sends every byte back.
func TestTerminalWebSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "tty") // t.TempDir is too long for a socket on macOS
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan *http.Request, 1)
	fake := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprint(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_, _ = io.Copy(c, rw)
	})}
	go fake.Serve(ln)
	defer fake.Close()

	s := newServer(t)
	s.Terminal = terminalProxy(sock)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	open := func(origin, cookie string) (net.Conn, *bufio.Reader, int) {
		t.Helper()
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprintf(c, "GET /terminal/ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n%sCookie: %s\r\n\r\n", addr, origin, cookie)
		br := bufio.NewReader(c)
		res, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c, br, res.StatusCode
	}
	good, own := s.cookieName()+"="+s.cookieValue(), "Origin: http://"+addr+"\r\n"
	for _, c := range []struct {
		name, origin, cookie string
		want                 int
	}{
		{"foreign origin", "Origin: http://evil.example\r\n", good, 403},
		{"other port", "Origin: http://127.0.0.1:1\r\n", good, 403},
		{"no origin", "", good, 403},
		{"no login", own, "", 401},
	} {
		conn, _, code := open(c.origin, c.cookie)
		conn.Close()
		if code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, code, c.want)
		}
	}
	conn, br, code := open(own, good)
	defer conn.Close()
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("WebSocket: got %d, want 101", code)
	}
	fmt.Fprint(conn, "hello")
	b := make([]byte, 5)
	if _, err := io.ReadFull(br, b); err != nil || string(b) != "hello" {
		t.Errorf("echo: %q %v", b, err)
	}
	if r := <-seen; r.URL.Path != "/terminal/ws" || r.Header.Get("Cookie") != "" {
		t.Errorf("ttyd got path %s, cookie %q", r.URL.Path, r.Header.Get("Cookie"))
	}
}

func TestTerminalNeedsTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, _, err := startTerminal(context.Background(), t.TempDir(), "/x/factory"); err == nil || !strings.Contains(err.Error(), "ttyd") {
		t.Errorf("got %v, want an error that names ttyd", err)
	}
}

func TestSessionName(t *testing.T) {
	a, b := sessionName("/a/my.app:x"), sessionName("/b/my.app:x")
	if a == b || strings.ContainsAny(a, ".: ") || !strings.HasPrefix(a, "my-app-x-") {
		t.Errorf("names: %q %q", a, b)
	}
}
