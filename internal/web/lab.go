package web

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"dwizard-factory/internal/sandbox"
)

// The Lab window (D61) reads the skill lab. The lab can hold passwords, so the page gets skill names and
// the .md files of reports/<skill>/, and nothing else.

type labReport struct {
	Skill string `json:"skill"`
	File  string `json:"file"` // <skill>/<name>.md, for GET /api/lab/reports/{file}
	Date  string `json:"date"` // YYYY-MM-DD: from the file name, else when the file was written
	mod   time.Time
}

var reportDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

// labSkills are the folders with a SKILL.md, in the two places where agents look for skills.
func (s *Server) labSkills() []string {
	out := []string{}
	for _, at := range []string{".github", ".agents"} {
		g, _ := filepath.Glob(filepath.Join(s.Lab, at, "skills", "*", "SKILL.md"))
		for _, p := range g {
			out = append(out, filepath.Base(filepath.Dir(p)))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// labRoot opens reports/. A path or a symlink cannot leave it: the agent in the lab can write there.
func (s *Server) labRoot() (*os.Root, error) {
	dir := filepath.Join(s.Lab, "reports")
	if fi, err := os.Lstat(dir); s.Lab == "" || err != nil || !fi.IsDir() {
		return nil, fs.ErrNotExist
	}
	return os.OpenRoot(dir)
}

// labReports lists reports/<skill>/*.md, newest first. Only regular files: no symlinks, no hidden names.
func labReports(root *os.Root) []labReport {
	out := []labReport{}
	files, _ := fs.Glob(root.FS(), "*/*.md")
	for _, f := range files {
		skill, name, _ := strings.Cut(f, "/")
		fi, err := root.Lstat(f)
		if err != nil || !fi.Mode().IsRegular() || strings.HasPrefix(skill, ".") || strings.HasPrefix(name, ".") {
			continue
		}
		date := reportDate.FindString(name)
		if date == "" {
			date = fi.ModTime().Format(time.DateOnly)
		}
		out = append(out, labReport{Skill: skill, File: f, Date: date, mod: fi.ModTime()})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date > out[j].Date
		}
		return out[i].mod.After(out[j].mod)
	})
	return out
}

func (s *Server) lab(w http.ResponseWriter, r *http.Request) {
	reports := []labReport{}
	if root, err := s.labRoot(); err == nil {
		defer root.Close()
		reports = labReports(root)
	}
	writeJSON(w, map[string]any{"busy": sandbox.LabBusy(s.F.Dir), "skills": s.labSkills(), "reports": reports})
}

// labReport serves one file of the list; anything not in the list is 404.
func (s *Server) labReport(w http.ResponseWriter, r *http.Request) {
	root, err := s.labRoot()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file := r.PathValue("file")
	if !slices.ContainsFunc(labReports(root), func(l labReport) bool { return l.File == file }) {
		http.NotFound(w, r)
		return
	}
	b, err := root.ReadFile(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(b)
}
