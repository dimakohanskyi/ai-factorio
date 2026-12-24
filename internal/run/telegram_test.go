package run

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"dwizard-factory/internal/config"
)

func TestTgSend(t *testing.T) {
	var path, chat, text, mode string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		path, chat, text, mode = r.URL.Path, r.Form.Get("chat_id"), r.Form.Get("text"), r.Form.Get("parse_mode")
	}))
	defer s.Close()
	t.Setenv("TG_TEST_TOKEN", "abc")
	tgSend(s.URL, &config.Telegram{TokenEnv: "TG_TEST_TOKEN", ChatID: 42}, Note{"✅", "chg<1>", "a & b"})
	if path != "/botabc/sendMessage" || chat != "42" || mode != "HTML" || text != "✅ <b>chg&lt;1&gt;</b>\na &amp; b" {
		t.Errorf("got %q %q %q %q", path, chat, mode, text)
	}
	path = ""
	tgSend(s.URL, &config.Telegram{Token: "direct", TokenEnv: "TG_TEST_TOKEN", ChatID: 42}, Note{})
	if path != "/botdirect/sendMessage" {
		t.Errorf("token: must win over token_env, got %q", path)
	}
	tgSend(s.URL, nil, Note{}) // no config: no call, no panic
}
