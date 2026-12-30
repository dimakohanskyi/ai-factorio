package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"ai-factorio/internal/config"
)

// minToken is the shortest AI_FACTORIO_WEB_TOKEN: the login has no limit on tries.
const minToken = 20

// takeToken is AI_FACTORIO_WEB_TOKEN, else a random one (given is false). The variable leaves the
// environment, so no child process gets it: not an agent, not the terminal.
func takeToken() (token string, given bool, err error) {
	token = config.Getenv("WEB_TOKEN")
	os.Unsetenv("AI_FACTORIO_WEB_TOKEN")
	os.Unsetenv("DWIZARD_WEB_TOKEN")
	if token != "" {
		if len(token) < minToken {
			return "", true, fmt.Errorf("web: AI_FACTORIO_WEB_TOKEN needs at least %d characters, for example from: openssl rand -hex 24", minToken)
		}
		return token, true, nil
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(b), false, nil
}

// guard: no other site may drive the factory. The Host must be a known name (DNS rebinding), an Origin, when
// sent with a change or to the terminal, must be this host, and no other site may show a page in a frame.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ponytail: without --host and not on loopback (Docker) every Host passes, only the login protects
		if (s.Host != "" || isLoopback(r.Context().Value(http.LocalAddrContextKey))) && !loopbackHost(r.Host) && !s.publicHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		// a WebSocket opens with a GET, and browsers always send its Origin
		ws := r.Header.Get("Upgrade") != ""
		if o := r.Header.Get("Origin"); ws || (o != "" && r.Method != http.MethodGet && r.Method != http.MethodHead) {
			if u, err := url.Parse(o); err != nil || u.Host != r.Host {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		next.ServeHTTP(w, r)
	})
}

// auth lets a request through that carries the token or the login cookie. A change needs the token itself:
// the browser adds a cookie by itself, also to a request that another page made.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		byToken := same(r.Header.Get("X-Factory-Token"), s.Token)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !byToken {
				http.Error(w, "missing or wrong token", http.StatusForbidden)
				return
			}
		} else if c, err := r.Cookie(s.cookieName()); !byToken && (err != nil || !same(c.Value, s.cookieValue())) {
			http.Error(w, "log in first", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// login is POST /api/login {token}: it sets the cookie.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var b struct{ Token string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&b); err != nil {
		http.Error(w, "login: bad JSON", http.StatusBadRequest)
		return
	}
	if !same(b.Token, s.Token) {
		http.Error(w, "wrong token", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: s.cookieValue(), Path: "/", MaxAge: 30 * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
	w.WriteHeader(http.StatusNoContent)
}

// session is GET /api/session: what a logged-in page needs, with the token that its actions send.
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"token": s.Token, "terminal": s.Terminal != nil})
}

// cookieName has the store in it: a browser sends the cookies of 127.0.0.1 to every port.
func (s *Server) cookieName() string { return "factory_" + storeKey(s.F.Dir) }

// cookieValue is made from the token, so a new token ends all logins.
func (s *Server) cookieValue() string {
	m := hmac.New(sha256.New, []byte(s.Token))
	m.Write([]byte("factory web login"))
	return hex.EncodeToString(m.Sum(nil))
}

func same(a, b string) bool {
	return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func hostname(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

func (s *Server) publicHost(hostport string) bool {
	return s.Host != "" && strings.EqualFold(hostname(hostport), s.Host)
}

func loopbackHost(hostport string) bool {
	host := hostname(hostport)
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func isLoopback(a any) bool {
	ta, ok := a.(*net.TCPAddr)
	return !ok || ta.IP.IsLoopback() // ponytail: unknown (tests) counts as loopback, the strict side
}
