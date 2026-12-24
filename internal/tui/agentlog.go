package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// agentLines is the short view of a log for the board: tool calls with time and result, the agent's
// own words, errors, and plain lines for a cmd step. It returns the last n lines; plain drops colors.
func agentLines(path string, n int, plain bool) []string {
	out := agentDoc(path, 256<<10, false, false)
	out = out[max(0, len(out)-n):]
	if !plain {
		for i, l := range out {
			if c := markColor(l); c != nil {
				out[i] = fg(c, l)
			}
		}
	}
	return out
}

// fold cuts a long block to 3 lines unless all is set.
func fold(s string, all bool) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l = strings.TrimRight(stripANSI(l), " \r"); l != "" {
			out = append(out, "          │ "+l)
		}
	}
	if !all && len(out) > 4 {
		out = append(out[:3], fmt.Sprintf("          │ … %d more lines (o opens all)", len(out)-3))
	}
	return out
}

var stampRe = regexp.MustCompile(`^(\d\d:\d\d:\d\d)? *`)

// markColor picks the color of a log or event line from its mark, after the time.
func markColor(l string) lipgloss.TerminalColor {
	r := []rune(stampRe.ReplaceAllString(l, ""))
	if len(r) == 0 {
		return nil
	}
	switch r[0] {
	case '✗', '!', '?', '⚠', '↩', '✋':
		return cOrange
	case '✓':
		return cGreen
	case '◆':
		return cBlue
	case '●':
		return cPurple
	case '▸', '│', '✻':
		return cDim
	}
	return nil
}

func clock(t time.Time) string {
	if t.IsZero() {
		return strings.Repeat(" ", 8)
	}
	return t.Local().Format("15:04:05")
}

type logLine struct {
	Type     string          `json:"type"`
	Subtype  string          `json:"subtype"`
	TS       time.Time       `json:"timestamp"`
	Written  time.Time       `json:"written_at"`
	Result   string          `json:"result"`
	ExitCode int             `json:"exitCode"`
	CostUSD  float64         `json:"total_cost_usd"`
	Duration int64           `json:"duration_ms"`
	Model    string          `json:"model"`
	Status   string          `json:"status"`
	Summary  string          `json:"summary"`
	URL      string          `json:"url"`
	Desc     string          `json:"description"`
	Kind     json.RawMessage `json:"kind"`
	Usage    struct {
		PremiumRequests float64 `json:"premiumRequests"`
		SessionMs       int64   `json:"sessionDurationMs"`
		CodeChanges     struct {
			Added   int `json:"linesAdded"`
			Removed int `json:"linesRemoved"`
		} `json:"codeChanges"`
	} `json:"usage"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Data struct {
		Content   string          `json:"content"`
		Message   string          `json:"message"`
		ToolName  string          `json:"toolName"`
		CallID    string          `json:"toolCallId"`
		Arguments json.RawMessage `json:"arguments"`
		Success   *bool           `json:"success"`
		Result    struct {
			Content string `json:"content"`
		} `json:"result"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Model      string `json:"model"`
		Selected   string `json:"selectedModel"`
		Effort     string `json:"reasoningEffort"`
		StatusCode int    `json:"statusCode"`
		Reason     string `json:"reason"`
		ServerName string `json:"serverName"`
		Status     string `json:"status"`
	} `json:"data"`
}

type block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Think   string          `json:"thinking"`
	Name    string          `json:"name"`
	ID      string          `json:"id"`
	UseID   string          `json:"tool_use_id"`
	IsError bool            `json:"is_error"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
}

// resultText is a claude tool result: a string or a list of text blocks.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bl []block
	json.Unmarshal(raw, &bl)
	for _, b := range bl {
		s += b.Text + "\n"
	}
	return s
}

// agentDoc renders the last size bytes of a log. JSON lines of claude (stream-json) and copilot (json)
// are understood; streamed fragments are skipped, their complete records follow. full adds tool
// output and reasoning, all unfolds them.
func agentDoc(path string, size int64, full, all bool) []string {
	raw := strings.Split(string(tailBytes(path, size)), "\n")
	if st, err := os.Stat(path); err == nil && st.Size() > size && len(raw) > 1 {
		raw = raw[1:] // the read starts inside a line
	}
	var out []string
	type call struct {
		line int
		at   time.Time
		out  []string // shown under the call
	}
	calls := map[string]*call{}
	var order []*call
	add := func(t time.Time, mark, s string) {
		for i, l := range strings.Split(strings.TrimSpace(s), "\n") {
			if l = strings.TrimRight(stripANSI(l), " "); l == "" {
				continue
			}
			switch {
			case i == 0 && mark != "":
				out = append(out, clock(t)+"  "+mark+" "+l)
			case mark != "":
				out = append(out, "            "+l)
			default:
				out = append(out, l)
			}
		}
	}
	start := func(t time.Time, id, name string, args json.RawMessage) {
		add(t, "▸", name+" "+argSummary(args))
		c := &call{line: len(out) - 1, at: t}
		calls[id] = c
		order = append(order, c)
	}
	end := func(t time.Time, id string, ok bool, output, why string) {
		c := calls[id]
		if c == nil {
			return // the call is before the read window
		}
		if t.Sub(c.at) >= time.Second && !c.at.IsZero() {
			out[c.line] += "  " + shortDur(t.Sub(c.at))
		}
		if !ok {
			out[c.line] = strings.Replace(out[c.line], "▸", "✗", 1)
			c.out = append(c.out, "          ! "+clean(cmpOr(why, output), 300))
		}
		if full {
			c.out = append(c.out, fold(output, all)...)
		}
	}
	for _, l := range raw {
		if !strings.HasPrefix(l, "{") {
			add(time.Time{}, "", l)
			continue
		}
		var e logLine
		// a field of another type in an unknown record must not drop the line: keep what did parse
		if err := json.Unmarshal([]byte(l), &e); err != nil && e.Type == "" {
			continue
		}
		t, d := e.TS, e.Data
		if t.IsZero() {
			t = e.Written
		}
		switch e.Type {
		case "assistant", "user": // claude
			var bl []block
			json.Unmarshal(e.Message.Content, &bl)
			for _, c := range bl {
				switch c.Type {
				case "text":
					if e.Type == "assistant" {
						add(t, "", c.Text)
					}
				case "thinking":
					if full && c.Think != "" {
						out = append(out, fold("✻ "+c.Think, all)...)
					}
				case "tool_use":
					start(t, c.ID, c.Name, c.Input)
				case "tool_result":
					end(t, c.UseID, !c.IsError, resultText(c.Content), "")
				}
			}
		case "system": // claude
			switch e.Subtype {
			case "init":
				add(t, "◆", "session start · "+e.Model)
			case "task_started":
				add(t, "◆", "task started · "+clean(e.Desc, 200))
			case "task_notification":
				add(t, "◆", fmt.Sprintf("task %s · %s · %s", e.Status, shortDur(time.Duration(e.Duration)*time.Millisecond), clean(e.Summary, 200)))
			case "vcs_state_changed":
				add(t, "◆", "git "+strings.Trim(string(e.Kind), `"`))
			case "code_change_published":
				add(t, "◆", "published "+e.URL)
			}
		case "result":
			if e.Result != "" && (len(out) == 0 || !strings.Contains(e.Result, strings.TrimSpace(out[len(out)-1]))) {
				add(t, "", e.Result)
			}
			sum := []string{"session end"}
			u := e.Usage
			if ms := max(u.SessionMs, e.Duration); ms > 0 {
				sum = append(sum, longDur(time.Duration(ms)*time.Millisecond))
			}
			if e.CostUSD > 0 {
				sum = append(sum, fmt.Sprintf("$%.2f", e.CostUSD))
			}
			if u.PremiumRequests > 0 {
				sum = append(sum, fmt.Sprintf("%.0f premium requests", u.PremiumRequests))
			}
			if n := u.CodeChanges; n.Added+n.Removed > 0 {
				sum = append(sum, fmt.Sprintf("+%d −%d lines", n.Added, n.Removed))
			}
			add(t, "◆", strings.Join(sum, " · "))
		case "assistant.message": // copilot
			add(t, "", d.Content)
		case "assistant.reasoning":
			if full && d.Content != "" {
				out = append(out, fold("✻ "+d.Content, all)...)
			}
		case "tool.execution_start":
			start(t, d.CallID, d.ToolName, d.Arguments)
		case "tool.execution_complete":
			end(t, d.CallID, d.Success == nil || *d.Success, d.Result.Content, d.Error.Message)
		case "session.start":
			add(t, "◆", strings.TrimSuffix("session start · "+d.Selected+" · "+d.Effort, " · "))
		case "session.mcp_server_status_changed":
			add(t, "◆", "MCP "+d.ServerName+" "+d.Status)
		case "session.info":
			add(t, "◆", clean(d.Message, 300))
		case "system.notification":
			add(t, "◆", clean(d.Content, 300))
		case "model.call_failure":
			s := "model call failed"
			if d.StatusCode > 0 {
				s += fmt.Sprintf(" (%d)", d.StatusCode)
			}
			add(t, "!", s)
		case "assistant.turn_retry":
			add(t, "!", "retry: "+d.Reason)
		}
	}
	// outputs go under their calls, from the end so that the earlier line numbers stay valid
	for _, c := range slices.Backward(order) {
		out = slices.Insert(out, c.line+1, c.out...)
	}
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var patchFileRe = regexp.MustCompile(`\*\*\* \w+ File: (.*)`)

// argSummary is the short form of a tool call's arguments: its description, command, path or pattern.
// Plain-text arguments (apply_patch) give the files of the patch.
func argSummary(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		var files []string
		for _, m := range patchFileRe.FindAllStringSubmatch(s, -1) {
			if f := shortPath(strings.TrimSpace(m[1])); !slices.Contains(files, f) {
				files = append(files, f)
			}
		}
		if len(files) > 0 {
			return clean(strings.Join(files, ", "), 120)
		}
		return clean(s, 120)
	}
	var a map[string]any
	if json.Unmarshal(raw, &a) != nil {
		return ""
	}
	for _, k := range []string{"description", "command", "file_path", "path", "pattern", "url", "prompt"} {
		if v, ok := a[k].(string); ok && v != "" {
			if k == "file_path" || k == "path" {
				v = shortPath(v)
			}
			return clean(v, 120)
		}
	}
	return ""
}

func shortPath(p string) string {
	parts := strings.Split(p, "/")
	if len(parts) > 2 {
		return ".../" + strings.Join(parts[len(parts)-2:], "/")
	}
	return p
}
