// Package stats keeps one row for each agent run, of all stores, in one SQLite file.
package stats

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"dwizard-factory/internal/sandbox"
)

// Row is one agent run. Log and Offset say where it is in the logs: a second write of the same run is ignored.
type Row struct {
	At                                   time.Time
	Project, Change, Step, Repo          string
	Round                                int
	Agent, Model, Mode, Verdict          string
	USD, Credits, Seconds                float64
	Input, Output, CacheRead, CacheWrite int64
	Exit                                 int
	Log                                  string
	Offset                               int64
}

const schema = `CREATE TABLE IF NOT EXISTS runs (
	at INTEGER, project TEXT, change TEXT, step TEXT, repo TEXT, round INTEGER,
	agent TEXT, model TEXT, mode TEXT, verdict TEXT,
	cost_usd REAL, credits REAL, seconds REAL,
	input_tokens INTEGER, output_tokens INTEGER, cache_read_tokens INTEGER, cache_write_tokens INTEGER,
	exit_code INTEGER, log TEXT, log_offset INTEGER,
	UNIQUE (log, log_offset))`

// Project is the name of a store in the statistics: its folder without "-store".
func Project(storeDir string) string {
	if a, err := filepath.Abs(storeDir); err == nil {
		storeDir = a
	}
	return strings.TrimSuffix(filepath.Base(storeDir), "-store")
}

func open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// several runner processes write at once: wait for the lock
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func insert(db *sql.DB, r Row) (bool, error) {
	res, err := db.Exec(`INSERT OR IGNORE INTO runs VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.At.Unix(), r.Project, r.Change, r.Step, r.Repo, r.Round, r.Agent, r.Model, r.Mode, r.Verdict,
		r.USD, r.Credits, r.Seconds, r.Input, r.Output, r.CacheRead, r.CacheWrite, r.Exit, r.Log, r.Offset)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Add writes one run. It creates the database at the first write.
func Add(path string, r Row) error {
	db, err := open(path)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = insert(db, r)
	return err
}

// Load reads all runs. No database is no runs.
func Load(path string) ([]Row, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}
	db, err := open(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	q, err := db.Query(`SELECT * FROM runs ORDER BY at`)
	if err != nil {
		return nil, err
	}
	defer q.Close()
	var out []Row
	for q.Next() {
		var r Row
		var at int64
		if err := q.Scan(&at, &r.Project, &r.Change, &r.Step, &r.Repo, &r.Round, &r.Agent, &r.Model, &r.Mode, &r.Verdict,
			&r.USD, &r.Credits, &r.Seconds, &r.Input, &r.Output, &r.CacheRead, &r.CacheWrite, &r.Exit, &r.Log, &r.Offset); err != nil {
			return nil, err
		}
		r.At = time.Unix(at, 0)
		out = append(out, r)
	}
	return out, q.Err()
}

var logName = regexp.MustCompile(`^(.+?)(?:--(.+))?-r?(\d+)$`)

// Import adds the runs of the agent logs of one store and returns how many were new. A change that a
// runner process works on now is left out: import again when it is done.
func Import(path, storeDir string) (int, error) {
	storeDir, err := filepath.Abs(storeDir)
	if err != nil {
		return 0, err
	}
	logs, err := filepath.Glob(filepath.Join(storeDir, "changes", "*", "logs", "*.log"))
	if err != nil {
		return 0, err
	}
	var rows []Row
	var sessions []string
	for _, p := range logs {
		dir := filepath.Dir(filepath.Dir(p))
		var st struct {
			Status, Mode string
			PID          int
		}
		if b, err := os.ReadFile(filepath.Join(dir, "state.json")); err == nil {
			_ = json.Unmarshal(b, &st)
		}
		if st.Status == "running" && st.PID > 0 && syscall.Kill(st.PID, 0) == nil {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return 0, err
		}
		info, err := os.Stat(p)
		if err != nil {
			return 0, err
		}
		base := strings.TrimSuffix(filepath.Base(p), ".log")
		m := logName.FindStringSubmatch(base)
		if m == nil {
			continue
		}
		round, _ := strconv.Atoi(m[3])
		runs := sandbox.Runs(b)
		for i, u := range runs {
			if u.Model == "" && u.USD == 0 && u.Credits == 0 {
				continue // a command log, or a fake agent
			}
			r := Row{At: u.At, Project: Project(storeDir), Change: filepath.Base(dir), Step: m[1], Repo: m[2], Round: round,
				Agent: u.Agent, Model: u.Model, Mode: st.Mode, USD: u.USD, Credits: u.Credits, Seconds: u.Duration.Seconds(),
				Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Log: p, Offset: u.Offset}
			if r.At.IsZero() {
				r.At = info.ModTime()
			}
			if i == len(runs)-1 {
				var res struct{ Verdict string }
				if b, err := os.ReadFile(filepath.Join(dir, "results", base+".json")); err == nil && json.Unmarshal(b, &res) == nil {
					r.Verdict = res.Verdict
				}
			}
			rows = append(rows, r)
			sessions = append(sessions, u.Session)
		}
	}
	// copilot reports the total of a session: take off what the session had reached before, oldest first
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return rows[order[i]].At.Before(rows[order[j]].At) })
	before := map[string]float64{}
	for _, i := range order {
		if s := sessions[i]; s != "" && rows[i].Credits > 0 {
			total := rows[i].Credits
			rows[i].Credits, before[s] = sandbox.OwnCredits(total, before[s]), total
		}
	}
	db, err := open(path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	n := 0
	for _, r := range rows {
		added, err := insert(db, r)
		if err != nil {
			return n, err
		}
		if added {
			n++
		}
	}
	return n, nil
}
