// Package ctx builds the ctx JSON an agent reads first. Contract: CONTRACTS.md section 6.
package ctx

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"ai-factorio/internal/config"
)

type Ctx struct {
	Change      string              `json:"change"`
	ChangeDir   string              `json:"change_dir"`
	Repo        string              `json:"repo,omitempty"`
	Repos       []string            `json:"repos"`
	WorkDir     string              `json:"work_dir"`
	RepoDirs    map[string]string   `json:"repo_dirs"`
	Base        string              `json:"base,omitempty"`
	GitHub      string              `json:"github,omitempty"`
	PR          int                 `json:"pr,omitempty"`
	SHA         string              `json:"sha,omitempty"`
	Step        string              `json:"step"`
	Round       int                 `json:"round"`
	ResultFile  string              `json:"result_file"`
	SkillDir    string              `json:"skill_dir,omitempty"`
	SkillsetDir string              `json:"skillset_dir"`
	Context     string              `json:"context,omitempty"`
	Rules       map[string][]string `json:"rules,omitempty"`
	Checks      map[string]string   `json:"checks,omitempty"`
	// ChecksFormat tells intake which checks.yaml it may write: 2 = image/setup/cache + plain commands
	// (this binary wraps them, D40). An older binary sends no field, so intake writes full docker commands.
	ChecksFormat int `json:"checks_format"`
	// Jira and JiraURL come from the `Jira:` line of the change's ticket.md (D39). Absent when the ticket has none.
	Jira    string `json:"jira,omitempty"`
	JiraURL string `json:"jira_url,omitempty"`
}

var jiraKey = regexp.MustCompile(`^[A-Z][A-Z0-9]+-[0-9]+$`)

// JiraLink reads the `Jira: <KEY> <url>` line of a ticket. A key that does not look like ABC-123 is
// left out, so no odd text reaches a PR. The url is kept only when it starts with https://.
func JiraLink(ticket string) (key, url string) {
	for _, l := range strings.Split(ticket, "\n") {
		if k, v, _ := strings.Cut(l, ":"); strings.TrimSpace(k) == "Jira" {
			f := strings.Fields(v)
			if len(f) == 0 || !jiraKey.MatchString(f[0]) {
				return "", ""
			}
			if len(f) > 1 && strings.HasPrefix(f[1], "https://") {
				url = f[1]
			}
			return f[0], url
		}
	}
	return "", ""
}

// ChecksFormat is the newest checks.yaml format this binary runs.
const ChecksFormat = 2

// Name is "<step>" or "<step>--<repo>", the base of result and log file names.
func Name(step, repo string) string {
	if repo == "" {
		return step
	}
	return step + "--" + repo
}

// File is "<step>[--<repo>]-r<n>" plus ext.
func File(step, repo string, round int, ext string) string {
	return fmt.Sprintf("%s-r%d%s", Name(step, repo), round, ext)
}

// SandboxChangeDir is the change folder as agents see it.
func SandboxChangeDir(change string) string { return "/store/changes/" + change }

// Build returns the ctx for one step run. workDir is inside the sandbox; empty for per-change steps.
func Build(f *config.Factory, change string, repos []string, s config.Step, repo string, round, pr int, workDir string) Ctx {
	set := s.Skillset
	if set == "" {
		set = f.Skillset
	}
	cd := SandboxChangeDir(change)
	dirs := map[string]string{}
	for _, r := range repos {
		dirs[r] = "/repos/" + r
	}
	c := Ctx{
		Change: change, ChangeDir: cd, Repo: repo, Repos: repos, WorkDir: workDir, RepoDirs: dirs, PR: pr,
		Step: s.ID, Round: round,
		ResultFile:  cd + "/results/" + File(s.ID, repo, round, ".json"),
		SkillsetDir: "/skillsets/" + set, ChecksFormat: ChecksFormat,
	}
	ticket, _ := os.ReadFile(filepath.Join(f.Dir, "changes", change, "ticket.md"))
	c.Jira, c.JiraURL = JiraLink(string(ticket))
	if s.Skill != "" {
		c.SkillDir = c.SkillsetDir + "/skills/" + s.Skill
	}
	if r, ok := f.Repos[repo]; ok {
		c.Base, c.GitHub, c.Context, c.Rules = r.Base, r.GitHub, r.Context, r.Rules
		c.Checks = Checks(f, change, repo)
	} else if repo == "" {
		// Per-change step (intake, propose, plan-review): no single repo, so join the context
		// and rules of every repo of the change. ponytail: a plain concatenation, no dedupe.
		var parts []string
		for _, name := range repos {
			r, ok := f.Repos[name]
			if !ok {
				continue
			}
			if strings.TrimSpace(r.Context) != "" {
				parts = append(parts, "## "+name+"\n"+strings.TrimSpace(r.Context))
			}
			for k, v := range r.Rules {
				if c.Rules == nil {
					c.Rules = map[string][]string{}
				}
				c.Rules[k] = append(c.Rules[k], v...)
			}
		}
		c.Context = strings.Join(parts, "\n\n")
	}
	return c
}

// Checks of one repo: the ones intake found (<change>/checks.yaml, D32), then factory.yaml
// `checks:` on top, which wins per name. A missing or bad checks.yaml counts as empty.
func Checks(f *config.Factory, change, repo string) map[string]string {
	var found map[string]map[string]string
	b, _ := os.ReadFile(filepath.Join(f.Dir, "changes", change, "checks.yaml"))
	_ = yaml.Unmarshal(b, &found)
	out := map[string]string{}
	for k, v := range found[repo] {
		out[k] = v
	}
	for k, v := range f.Repos[repo].Checks {
		out[k] = v
	}
	if out["image"] != "" {
		return InImage(out, repo)
	}
	return out
}

// Keys of a format-2 checks block that are not checks.
var notChecks = map[string]bool{"image": true, "setup": true, "cache": true}

// CheckTag is the image the checks run in: ai-factorio-check:<hash of image and setup>. Same image and
// setup = same tag, so every change and clone of every repo with that setup shares one image.
func CheckTag(image, setup string) string {
	return fmt.Sprintf("ai-factorio-check:%x", sha256.Sum256([]byte(image+"\n"+setup)))[:26]
}

// InImage turns format-2 checks (image, setup, cache, plain commands) into docker commands (D40).
// Each command first makes the check image if this sandbox's docker lacks it: run setup in image
// once, commit the container as CheckTag. Later runs skip setup. Setup installs tools only and never
// sees the repo. cache: dirs (space-separated) kept in named volumes between runs, e.g. /root/.cache.
// ponytail: two checks that start at once on a new sandbox both run setup; the last commit wins.
func InImage(checks map[string]string, repo string) map[string]string {
	image, setup := checks["image"], strings.TrimSpace(checks["setup"])
	tag, prep := image, ""
	if setup != "" {
		tag = CheckTag(image, setup)
		prep = fmt.Sprintf(`{ docker image inspect %[1]s >/dev/null 2>&1 || { c=ai-factorio-setup-$$; docker run --name $c %[2]s sh -c %[3]s && docker commit -c "LABEL ai-factorio.check=1" $c %[1]s >/dev/null; s=$?; docker rm -f $c >/dev/null; [ $s = 0 ]; }; } && `,
			tag, image, shq(setup))
	}
	vols := ""
	for _, p := range strings.Fields(checks["cache"]) {
		vols += fmt.Sprintf(" -v %s:%s", volName(repo, p), p)
	}
	out := map[string]string{}
	for k, v := range checks {
		if notChecks[k] {
			continue
		}
		out[k] = fmt.Sprintf(`%sdocker run --rm -v "$PWD":/w -w /w%s %s sh -c %s`, prep, vols, tag, shq(v))
	}
	return out
}

var volBad = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

// volName is the cache volume of one repo dir. Prune keeps volumes named ai-factorio-cache-*.
func volName(repo, dir string) string {
	return "ai-factorio-cache-" + volBad.ReplaceAllString(repo+"-"+strings.Trim(dir, "/"), "_")
}

// shq quotes s for sh as one word.
func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Write stores the ctx at <changeDir>/ctx/<step>[--<repo>].json and returns the sandbox path.
// Per step, so steps of one parallel group (code-review, qa) never overwrite each other's ctx.
func Write(hostChangeDir string, c Ctx) (string, error) {
	name := c.Step
	if c.Repo != "" {
		name += "--" + c.Repo
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(hostChangeDir, "ctx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), append(b, '\n'), 0o644); err != nil {
		return "", err
	}
	return c.ChangeDir + "/ctx/" + name + ".json", nil
}
