package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type workerRecord struct {
	Gap        string `json:"gap"`
	ID         string `json:"id"`
	Branch     string `json:"branch"`
	Worktree   string `json:"worktree"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	Verified   bool   `json:"verified"`
	ReportPath string `json:"report_path,omitempty"`
	Summary    string `json:"summary,omitempty"`
}

type bridgeWorkers struct{ cfg config }

type gapSpec struct {
	Goal         string
	Owns, Checks []string
}

var gaps = map[string]gapSpec{
	"power":            {"Implement fair first-lab steam power with current research unlocks and a game-generated layout.", []string{"directives/", "mod/script/works.lua", "mod/script/hands.lua", "bridge/*test.go"}, []string{"cd bridge && go test ./...", "CREWMATE_INTEGRATION=1 go test -run Integration -v"}},
	"research_queue":   {"Add an opt-in, validated campaign action to queue one currently researchable technology without auto mode.", []string{"mod/script/api.lua", "mod/script/job.lua", "bridge/mcp.go", "bridge/*test.go"}, []string{"cd bridge && go test ./..."}},
	"automation":       {"Implement the next narrow fair factory capability needed for current Space Age progress; avoid a general planner.", []string{"directives/", "mod/script/works.lua", "mod/script/hands.lua", "bridge/*test.go"}, []string{"cd bridge && go test ./..."}},
	"space_travel":     {"Determine and implement a fair route for unattached Crew to reach required Space Age surfaces; report a proof or exact blocker.", []string{"mod/script/body.lua", "mod/script/api.lua", "mod/script/works.lua", "bridge/*test.go"}, []string{"cd bridge && go test ./..."}},
	"navigation":       {"Fix the Crew body failing to move or reach resources (walk/path following, unreachable-patch handling) so plan steps cannot stall forever.", []string{"mod/script/body.lua", "mod/script/plan.lua", "mod/script/hands.lua", "mod/script/works.lua", "bridge/*test.go"}, []string{"cd bridge && go test ./..."}},
	"victory_evidence": {"Add read-only authoritative Space Age victory and platform-location evidence to the Crew interface.", []string{"mod/script/senses.lua", "mod/script/api.lua", "bridge/*test.go"}, []string{"cd bridge && go test ./..."}},
}

func runCommand(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func (w *bridgeWorkers) Start(ctx context.Context, gap string) (*workerRecord, error) {
	spec, ok := gaps[gap]
	if !ok {
		return nil, fmt.Errorf("unsupported gap %q", gap)
	}
	stamp := time.Now().UTC().Format("20060102T150405")
	branch := "worker/victory-" + gap + "-" + stamp
	worktree := filepath.Join(w.cfg.Worktrees, "factorio-victory-"+gap+"-"+stamp)
	if _, err := runCommand(ctx, w.cfg.Repo, "git", "worktree", "add", "-b", branch, worktree, "master"); err != nil {
		return nil, err
	}
	jobDir := filepath.Join(w.cfg.State, "workers", stamp+"-"+gap)
	if err := os.MkdirAll(jobDir, 0700); err != nil {
		return nil, err
	}
	detail := fmt.Sprintf("Role: coding worker\nGoal: %s\nOwned paths: %s\nAvoid: campaign state, live server, saves, unrelated games and services. Preserve fair play. Inspect live campaign telemetry read-only. Do not commit or restart the active campaign. Return a bounded implementation or exact blocker.\nReuse existing local work first; inventory of local repos, worktrees and interfaces: %s\nLatest EPM observation reason: see %s\nChecks: %s\nReport detail must list changes, checks and results, open items and artifacts. Final reply exactly:\nreport: v2\nstatus: done | partial | blocked | failed\nsummary: one sentence\nchecks: pass | fail | partial | none\ndetail: /absolute/path/to/report.md\n", spec.Goal, strings.Join(spec.Owns, ", "), localWorkPath(w.cfg), filepath.Join(w.cfg.State, "status.json"), strings.Join(spec.Checks, "; "))
	detailPath := filepath.Join(jobDir, "task.md")
	if err := os.WriteFile(detailPath, []byte(detail), 0600); err != nil {
		return nil, err
	}
	prompt := fmt.Sprintf("task: v1\ngoal: %s\nowns: [%s]\navoid: [live campaign, unrelated games]\nchecks: [%s]\ncomplexity: deep\ndetail: %s\n", spec.Goal, strings.Join(spec.Owns, ", "), strings.Join(spec.Checks, ", "), detailPath)
	promptPath := filepath.Join(jobDir, "prompt.yaml")
	if err := os.WriteFile(promptPath, []byte(prompt), 0600); err != nil {
		return nil, err
	}
	out, err := runCommand(ctx, worktree, "agent-bridge", "start", "--agent", "codex", "--role", "coder", "--cwd", worktree, "--name", "victory-"+gap, "--prompt-file", promptPath, "--write")
	if err != nil {
		return nil, err
	}
	id, err := parseStartedID(out)
	if err != nil {
		return nil, err
	}
	return &workerRecord{Gap: gap, ID: id, Branch: branch, Worktree: worktree, Status: "running", Detail: "supervised coding worker started"}, nil
}

var jobIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[0-9]+$`)

// parseStartedID reads the bare job id that agent-bridge start prints last.
func parseStartedID(out []byte) (string, error) {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	id := strings.TrimSpace(lines[len(lines)-1])
	if !jobIDPattern.MatchString(id) {
		return "", fmt.Errorf("agent-bridge start gave unexpected result: %s", strings.TrimSpace(string(out)))
	}
	return id, nil
}

func localWorkPath(cfg config) string { return filepath.Join(cfg.State, "local-work.md") }

var reportPattern = regexp.MustCompile(`(?m)^report: v2\s*$`)

func (w *bridgeWorkers) Refresh(ctx context.Context, rec *workerRecord) (string, error) {
	if rec.ID == "" {
		return "blocked-worker", nil
	}
	if rec.Verified {
		return "awaiting-integration", nil
	}
	out, err := runCommand(ctx, w.cfg.Repo, "agent-bridge", "show", rec.ID)
	if err != nil {
		return "", err
	}
	var job struct {
		Status     string `json:"status"`
		ResultPath string `json:"result_path"`
	}
	if err := json.Unmarshal(out, &job); err != nil {
		return "", err
	}
	rec.Status = job.Status
	switch job.Status {
	case "queued", "running":
		rec.Detail = "worker active"
		return "worker-running", nil
	case "completed":
		report, err := os.ReadFile(job.ResultPath)
		if err != nil {
			return "", err
		}
		if !reportPattern.Match(report) {
			rec.Detail = "worker report does not follow v2 format"
			return "blocked-worker", nil
		}
		lines := strings.Split(string(report), "\n")
		var detailPath, status, checks, summary string
		for _, line := range lines {
			if x, ok := strings.CutPrefix(line, "detail: "); ok {
				detailPath = strings.TrimSpace(x)
			}
			if x, ok := strings.CutPrefix(line, "status: "); ok {
				status = strings.TrimSpace(x)
			}
			if x, ok := strings.CutPrefix(line, "checks: "); ok {
				checks = strings.TrimSpace(x)
			}
			if x, ok := strings.CutPrefix(line, "summary: "); ok {
				summary = strings.TrimSpace(x)
			}
		}
		// Sandboxed workers often cannot run socket-based checks, so "partial" is
		// accepted here; the host gate below runs the tests for real.
		if status != "done" || (checks != "pass" && checks != "partial") || summary == "" || !filepath.IsAbs(detailPath) {
			rec.Detail = "worker did not report a checked completion; inspect " + job.ResultPath
			return "blocked-worker", nil
		}
		info, err := os.Stat(detailPath)
		if err != nil {
			rec.Detail = "worker report detail missing"
			return "blocked-worker", nil
		}
		if info.Size() > 1<<20 {
			rec.Detail = "worker report detail exceeds 1 MiB"
			return "blocked-worker", nil
		}
		if _, err := os.ReadFile(detailPath); err != nil {
			rec.Detail = "worker report detail unreadable: " + err.Error()
			return "blocked-worker", nil
		}
		rec.ReportPath = detailPath
		rec.Summary = summary
		if _, err := runCommand(ctx, rec.Worktree, "git", "diff", "--check"); err != nil {
			rec.Detail = "diff check failed: " + err.Error()
			return "blocked-worker", nil
		}
		if _, err := runCommand(ctx, filepath.Join(rec.Worktree, "bridge"), "go", "test", "./..."); err != nil {
			rec.Detail = "integration test gate failed: " + err.Error()
			return "blocked-worker", nil
		}
		rec.Verified = true
		rec.Detail = summary + "; report and Go tests pass; host must review and integrate before campaign uses this code"
		return "awaiting-integration", nil
	case "halted", "halted_usage", "failed", "lost":
		rec.Detail = "worker ended " + job.Status + "; inspect " + job.ResultPath
		return "blocked-worker", nil
	default:
		rec.Detail = "unknown worker status " + job.Status
		return "blocked-worker", nil
	}
}
