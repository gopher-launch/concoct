package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopher-launch/concoct/internal/codexapp"
	"github.com/gopher-launch/concoct/internal/handoff"
	"github.com/gopher-launch/concoct/internal/stop"
)

type rejectedReviewRunner struct {
	repo, evidence     string
	turns              int
	phaseLess          bool
	preferenceRejected bool
	validReview        bool
	block              bool
	interrupt          bool
	advance            func(int)
	stopped            bool
}

func (r *rejectedReviewRunner) Models(context.Context) ([]codexapp.Model, error) {
	model := codexapp.Model{Model: "test-model", IsDefault: true}
	for _, effort := range []string{"medium", "high"} {
		model.SupportedReasoningEfforts = append(model.SupportedReasoningEfforts, struct {
			ReasoningEffort string `json:"reasoningEffort"`
		}{effort})
	}
	return []codexapp.Model{model}, nil
}
func (r *rejectedReviewRunner) StartThread(_ context.Context, cwd string, s codexapp.RoleSettings, _ []codexapp.ToolSpec) (codexapp.Thread, error) {
	if cwd != r.repo {
		return codexapp.Thread{}, fmt.Errorf("wrong checkout")
	}
	return codexapp.Thread{ID: s.Role + "-thread"}, nil
}
func (r *rejectedReviewRunner) ResumeThread(_ context.Context, id string, _ bool, _ codexapp.RoleSettings) (codexapp.Thread, error) {
	return codexapp.Thread{ID: id}, nil
}
func (r *rejectedReviewRunner) RunRoleTurn(ctx context.Context, id, prompt string, settings codexapp.RoleSettings, emit func(codexapp.Event)) (codexapp.TurnOutcome, error) {
	r.turns++
	if r.advance != nil {
		r.advance(r.turns)
	}
	turnID := fmt.Sprintf("turn-%d", r.turns)
	emit(codexapp.Event{Kind: "turn/started", ThreadID: id, TurnID: turnID})
	if r.interrupt {
		err := ctx.Err()
		if err == nil {
			err = context.Canceled
		}
		return codexapp.TurnOutcome{ThreadID: id, TurnID: turnID, Status: "interrupted"}, err
	}
	candidate := "wrong-candidate"
	taskID := "APP-002"
	disposition, summary := "approved", "Approved wrong candidate"
	phase := "final_answer"
	evidence := r.evidence
	var question any
	if r.phaseLess {
		taskID, candidate, disposition, summary, phase, evidence = "", "", "no_suitable_work", "Nothing ready", "", ""
	} else if r.block && settings.Role == "reagent" {
		taskID, candidate, disposition, summary, evidence = "", "", "decision_required", "Operator input required", ""
		question = map[string]string{"text": "Choose a mode?"}
	} else if r.preferenceRejected && settings.Role == "reagent" {
		taskID, candidate, disposition, summary = "", "", "task_preference_rejected", "APP-999 is planned and not eligible"
		evidence = ""
	} else if settings.Role == "reagent" {
		gitFlow(r.repo, "switch", "-qc", "task/APP-002")
		if err := os.WriteFile(filepath.Join(r.repo, "feature.txt"), []byte("ready\n"), 0600); err != nil {
			return codexapp.TurnOutcome{}, err
		}
		gitFlow(r.repo, "add", "feature.txt")
		gitFlow(r.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "candidate")
		candidate = gitFlow(r.repo, "rev-parse", "HEAD")
		const startMarker, endMarker = "checkpoint outside the product repository at ", ". Use this exact pre-selection path"
		start := strings.Index(prompt, startMarker)
		end := strings.Index(prompt, endMarker)
		if start < 0 || end < start {
			return codexapp.TurnOutcome{}, fmt.Errorf("reagent prompt omitted evidence namespace")
		}
		r.evidence = prompt[start+len(startMarker) : end]
		if err := os.MkdirAll(filepath.Dir(r.evidence), 0700); err != nil {
			return codexapp.TurnOutcome{}, err
		}
		if err := os.WriteFile(r.evidence, []byte("# Task evidence\n"), 0600); err != nil {
			return codexapp.TurnOutcome{}, err
		}
		disposition, summary = "ready_for_review", "Candidate ready"
		evidence = r.evidence
	} else if r.validReview {
		candidate = gitFlow(r.repo, "rev-parse", "HEAD")
		disposition, summary = "approved", "Candidate approved"
		const startMarker, endMarker = "Write your assessment outside the product repository to ", ". Include task ID"
		start := strings.Index(prompt, startMarker)
		end := strings.Index(prompt, endMarker)
		if start < 0 || end < start {
			return codexapp.TurnOutcome{}, fmt.Errorf("iragent prompt omitted review evidence path")
		}
		evidence = prompt[start+len(startMarker) : end]
		if err := os.WriteFile(evidence, []byte("# Review evidence\n"), 0600); err != nil {
			return codexapp.TurnOutcome{}, err
		}
	}
	result, _ := json.Marshal(map[string]any{"disposition": disposition, "summary": summary, "task_id": taskID, "candidate": candidate, "findings": nil, "evidence": evidence, "question": question})
	item, _ := json.Marshal(map[string]any{"item": map[string]any{"id": "final", "type": "agentMessage", "phase": phase, "text": string(result)}})
	emit(codexapp.Event{Kind: "item/completed", ThreadID: id, TurnID: turnID, Raw: item})
	emit(codexapp.Event{Kind: "turn/completed", ThreadID: id, TurnID: turnID, Raw: []byte(`{"turn":{"status":"completed"}}`)})
	return codexapp.TurnOutcome{ThreadID: id, TurnID: turnID, Status: "completed", FinalText: string(result)}, nil
}
func (r *rejectedReviewRunner) Stop(context.Context, string, string) stop.Result {
	r.stopped = true
	return stop.Result{Status: "stopped_safely"}
}
func (r *rejectedReviewRunner) Close() error { return nil }

func gitFlow(repo string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %s: %v", args, out, err))
	}
	return strings.TrimSpace(string(out))
}

func flowRepo(t *testing.T) (string, string) {
	t.Helper()
	repo, root := t.TempDir(), t.TempDir()
	gitFlow(repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "roadmap.md"), []byte("# Roadmap\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitFlow(repo, "add", "roadmap.md")
	gitFlow(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "base")
	return repo, root
}

type flowClock struct{ current time.Time }

func (c *flowClock) Now() time.Time              { return c.current }
func (c *flowClock) Advance(value time.Duration) { c.current = c.current.Add(value) }

func flowOpen(runner handoff.Runner) opener {
	return func(context.Context, string, io.Writer) (handoff.Runner, error) { return runner, nil }
}

func TestRunClockSpansMultipleTurnsAndResetsForContinuation(t *testing.T) {
	repo, root := flowRepo(t)
	clock := &flowClock{current: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)}
	runner := &rejectedReviewRunner{
		repo: repo, validReview: true,
		advance: func(turn int) {
			if turn == 1 {
				clock.Advance(2 * time.Second)
			} else {
				clock.Advance(3 * time.Second)
			}
		},
	}
	var stdout, stderr bytes.Buffer
	exit := runWithClock(context.Background(), []string{"run", "--repo", repo, "--root", root}, &stdout, &stderr, flowOpen(runner), clock.Now)
	if exit != 12 || runner.turns != 2 || stderr.Len() != 0 || !strings.Contains(stdout.String(), "Status: awaiting-approval") || !strings.Contains(stdout.String(), "Elapsed: 5s") {
		t.Fatalf("multi-turn timing: exit=%d turns=%d stdout=%q stderr=%q", exit, runner.turns, stdout.String(), stderr.String())
	}

	continuationStart := clock.current
	reads := 0
	continuationNow := func() time.Time {
		reads++
		if reads == 1 {
			return continuationStart
		}
		return continuationStart.Add(750 * time.Millisecond)
	}
	stdout.Reset()
	stderr.Reset()
	exit = runWithClock(context.Background(), []string{"run", "--repo", repo, "--root", root}, &stdout, &stderr, func(context.Context, string, io.Writer) (handoff.Runner, error) {
		t.Fatal("approval-wait continuation opened a provider")
		return nil, nil
	}, continuationNow)
	if exit != 12 || runner.turns != 2 || stderr.Len() != 0 || !strings.Contains(stdout.String(), "Elapsed: 750ms") || strings.Contains(stdout.String(), "Elapsed: 5.75s") {
		t.Fatalf("continuation timing did not reset: exit=%d turns=%d stdout=%q stderr=%q", exit, runner.turns, stdout.String(), stderr.String())
	}
}

func TestRunClockHandledTerminalPaths(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		configure   func(*rejectedReviewRunner, *flowClock)
		cancel      bool
		wantExit    int
		wantStatus  string
		wantElapsed string
		wantQuiet   bool
		wantStopped bool
	}{
		{name: "quiet completion", args: []string{"--quiet"}, configure: func(r *rejectedReviewRunner, c *flowClock) {
			r.phaseLess = true
			r.advance = func(int) { c.Advance(1250 * time.Millisecond) }
		}, wantExit: 0, wantStatus: "Status: no-suitable-work", wantElapsed: "Elapsed: 1.25s", wantQuiet: true},
		{name: "operator input stop", configure: func(r *rejectedReviewRunner, c *flowClock) {
			r.block = true
			r.advance = func(int) { c.Advance(3 * time.Second) }
		}, wantExit: 10, wantStatus: "Status: blocked", wantElapsed: "Elapsed: 3s"},
		{name: "handled multi-turn error", configure: func(r *rejectedReviewRunner, c *flowClock) {
			r.advance = func(turn int) {
				if turn == 1 {
					c.Advance(time.Second)
				} else {
					c.Advance(4 * time.Second)
				}
			}
		}, wantExit: 2, wantStatus: "Status: invalid-result", wantElapsed: "Elapsed: 5s"},
		{name: "interruption", configure: func(r *rejectedReviewRunner, c *flowClock) {
			r.interrupt = true
			r.advance = func(int) { c.Advance(4 * time.Second) }
		}, cancel: true, wantExit: 2, wantStatus: "Status: execution-failed", wantElapsed: "Elapsed: 4s", wantStopped: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, root := flowRepo(t)
			clock := &flowClock{current: time.Date(2026, 11, 28, 11, 0, 0, 0, time.UTC)}
			runner := &rejectedReviewRunner{repo: repo}
			tc.configure(runner, clock)
			ctx := context.Background()
			if tc.cancel {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			args := append([]string{"run", "--repo", repo, "--root", root}, tc.args...)
			var stdout, stderr bytes.Buffer
			exit := runWithClock(ctx, args, &stdout, &stderr, flowOpen(runner), clock.Now)
			if exit != tc.wantExit || !strings.Contains(stdout.String(), tc.wantStatus) || !strings.Contains(stdout.String(), tc.wantElapsed) || runner.stopped != tc.wantStopped {
				t.Fatalf("terminal path: exit=%d stopped=%v stdout=%q stderr=%q", exit, runner.stopped, stdout.String(), stderr.String())
			}
			if tc.wantQuiet && strings.Contains(stdout.String(), "[reagent result]") {
				t.Fatalf("quiet run emitted agent result: %q", stdout.String())
			}
		})
	}
}

func TestRunClockJSONSummaryIsNumericAndUnprefixed(t *testing.T) {
	repo, root := flowRepo(t)
	clock := &flowClock{current: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)}
	runner := &rejectedReviewRunner{repo: repo, phaseLess: true, advance: func(int) { clock.Advance(2250 * time.Millisecond) }}
	var stdout, stderr bytes.Buffer
	exit := runWithClock(context.Background(), []string{"run", "--repo", repo, "--root", root, "--json"}, &stdout, &stderr, flowOpen(runner), clock.Now)
	lines := bytes.Split(bytes.TrimSpace(stdout.Bytes()), []byte("\n"))
	if exit != 0 || stderr.Len() != 0 || len(lines) < 1 {
		t.Fatalf("JSON run: exit=%d stdout=%q stderr=%q", exit, stdout.String(), stderr.String())
	}
	var summary map[string]any
	if err := json.Unmarshal(lines[len(lines)-1], &summary); err != nil {
		t.Fatalf("final JSON summary: %v: %q", err, lines[len(lines)-1])
	}
	if summary["phase"] != "no_suitable_work" || summary["invocation_duration_ms"] != float64(2250) || strings.Contains(stdout.String(), "[2026-") {
		t.Fatalf("JSON timing summary: %#v output=%q", summary, stdout.String())
	}
}

func TestRejectedReviewIsNotAnnouncedAsApproval(t *testing.T) {
	repo, root := flowRepo(t)
	runner := &rejectedReviewRunner{repo: repo, evidence: filepath.Join(root, "task.md")}
	var stdout, stderr bytes.Buffer
	exit := run(context.Background(), []string{"run", "--repo", repo, "--root", root}, &stdout, &stderr, func(context.Context, string, io.Writer) (handoff.Runner, error) { return runner, nil })
	if exit != 2 || runner.turns != 2 || !strings.Contains(stdout.String(), "[reagent result] ready-for-review: Candidate ready") || !strings.Contains(stdout.String(), "Status: invalid-result") || !strings.Contains(stdout.String(), "Elapsed:") || strings.Contains(stdout.String(), "[iragent result] approved") || strings.Contains(stdout.String(), "Approved wrong candidate") || !strings.Contains(stderr.String(), "review result identity") {
		t.Fatalf("rejected review presentation: exit=%d turns=%d stdout=%q stderr=%q", exit, runner.turns, stdout.String(), stderr.String())
	}
}

func TestPhaseLessFinalResultIsLabeledAfterSuccessfulRun(t *testing.T) {
	repo, root := flowRepo(t)
	runner := &rejectedReviewRunner{repo: repo, evidence: filepath.Join(root, "task.md"), phaseLess: true}
	var stdout, stderr bytes.Buffer
	exit := run(context.Background(), []string{"run", "--repo", repo, "--root", root}, &stdout, &stderr, func(context.Context, string, io.Writer) (handoff.Runner, error) { return runner, nil })
	if exit != 0 || runner.turns != 1 || !strings.Contains(stdout.String(), "[reagent result] no-suitable-work: Nothing ready") || !strings.Contains(stdout.String(), "Elapsed:") || strings.Contains(stdout.String(), "[reagent] Nothing ready") || stderr.Len() != 0 {
		t.Fatalf("phase-less final presentation: exit=%d turns=%d stdout=%q stderr=%q", exit, runner.turns, stdout.String(), stderr.String())
	}
}

func TestPreferredTaskDeclineIsDisplayedAsSuccessfulNormalOutcome(t *testing.T) {
	repo, root := flowRepo(t)
	runner := &rejectedReviewRunner{repo: repo, preferenceRejected: true}
	var stdout, stderr bytes.Buffer
	exit := run(context.Background(), []string{"run", "--repo", repo, "--root", root, "--prefer-task", "APP-999"}, &stdout, &stderr, func(context.Context, string, io.Writer) (handoff.Runner, error) { return runner, nil })
	for _, want := range []string{"[reagent result] task-preference-rejected: APP-999 is planned and not eligible", "Status: task-preference-rejected", "Invocations: 1/12"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("decline output lacks %q: exit=%d stdout=%q stderr=%q", want, exit, stdout.String(), stderr.String())
		}
	}
	if exit != 0 || runner.turns != 1 || stderr.Len() != 0 {
		t.Fatalf("decline was not a successful single-turn outcome: exit=%d turns=%d stdout=%q stderr=%q", exit, runner.turns, stdout.String(), stderr.String())
	}
}

func TestRejectedReviewJSONHasNoAgentApprovalRecord(t *testing.T) {
	repo, root := flowRepo(t)
	runner := &rejectedReviewRunner{repo: repo, evidence: filepath.Join(root, "task.md")}
	var stdout, stderr bytes.Buffer
	exit := run(context.Background(), []string{"run", "--repo", repo, "--root", root, "--json"}, &stdout, &stderr, func(context.Context, string, io.Writer) (handoff.Runner, error) { return runner, nil })
	if exit != 2 || strings.Count(stdout.String(), `"type":"agent-result"`) != 1 || !strings.Contains(stdout.String(), `"disposition":"ready-for-review"`) {
		t.Fatalf("rejected JSON review presentation: exit=%d stdout=%q stderr=%q", exit, stdout.String(), stderr.String())
	}
}
