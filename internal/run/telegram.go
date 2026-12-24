package run

import (
	"html"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"dwizard-factory/internal/config"
)

var tgClient = &http.Client{Timeout: 5 * time.Second}

// tgText is the Telegram form of n: "icon <b>change</b>" then the text on the next line. HTML parse mode, so escape.
func tgText(n Note) string {
	return n.Icon + " <b>" + html.EscapeString(n.Change) + "</b>\n" + html.EscapeString(n.Text)
}

// tgSend posts n to the Telegram bot of factory.yaml. No config: no-op. Errors are ignored, like osascript.
// base is the API root (a test passes its own server).
func tgSend(base string, t *config.Telegram, n Note) {
	if t == nil || t.ChatID == 0 {
		return
	}
	tok := t.Token
	if tok == "" {
		tok = os.Getenv(t.TokenEnv)
	}
	if tok == "" {
		return
	}
	resp, err := tgClient.PostForm(base+"/bot"+tok+"/sendMessage",
		url.Values{"chat_id": {strconv.FormatInt(t.ChatID, 10)}, "text": {tgText(n)}, "parse_mode": {"HTML"}})
	if err == nil {
		resp.Body.Close()
	}
}
