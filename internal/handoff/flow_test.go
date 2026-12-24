package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopher-launch/concoct/internal/codexapp"
	"github.com/gopher-launch/concoct/internal/stop"
)

type flowRunner struct {
	repo, root             string
	turns, starts, resumes int
	prompts                []string
	roles                  []string
	replacementRole        string
	replacementUsed        bool
	failReplacementStart   bool
	failedStartOnce        bool
	blocker                bool
	reviewBlocker          bool
	integrationFailure     bool
	staleReviewEvidence    bool
	linkedReviewEvidence   bool
	thirdReviewAlias       string
	canonicalTaskEvidence  string
}

func (f *flowRunner) Models(context.Context) ([]codexapp.Model, error) { return model(), nil }
func (f *flowRunner) StartThread(_ context.Context, cwd string, s codexapp.RoleSettings, _ []codexapp.ToolSpec) (codexapp.Thread, error) {
	if cwd != f.repo {
		return codexapp.Thread{}, fmt.Errorf("wrong checkout")
	}
	if f.failReplacementStart && f.replacementUsed && !f.failedStartOnce {
		f.failedStartOnce = true
		return codexapp.Thread{}, errors.New("replacement launch unavailable")
	}
	f.starts++
	return codexapp.Thread{ID: fmt.Sprintf("%s-%d", s.Role, f.starts)}, nil
}
func (f *flowRunner) ResumeThread(_ context.Context, id string, hadTurn bool, s codexapp.RoleSettings) (codexapp.Thread, error) {
	f.resumes++
	if !hadTurn {
		return codexapp.Thread{}, fmt.Errorf("completed role turn was not retained")
	}
	if f.replacementRole == s.Role && !f.replacementUsed {
		f.replacementUsed = true
		return codexapp.Thread{}, errors.New("session unavailable")
	}
	return codexapp.Thread{ID: id}, nil
}
func (f *flowRunner) Stop(context.Context, string, string) stop.Result {
	return stop.Result{Status: "stopped_safely"}
}
func (f *flowRunner) Close() error { return nil }
func flowResult(disposition, summary, task, candidate string, findings []string, question *codexapp.RoleQuestion) string {
	body, _ := json.Marshal(map[string]any{"disposition": disposition, "summary": summary, "task_id": task, "candidate": candidate, "findings": findings, "evidence": nil, "question": question})
	return string(body)
}
func (f *flowRunner) RunRoleTurn(_ context.Context, id, prompt string, s codexapp.RoleSettings, onEvent func(codexapp.Event)) (codexapp.TurnOutcome, error) {
	f.prompts = append(f.prompts, prompt)
	f.roles = append(f.roles, s.Role)
	step := f.turns
	f.turns++
	onEvent(codexapp.Event{Kind: "turn/started", ThreadID: id, TurnID: fmt.Sprintf("turn-%d", step+1)})
	selectedRoadmap := selectedRoadmapInPrompt(prompt)
	taskEvidence := taskEvidencePath(f.root, selectedRoadmap, "APP-002")
	if f.canonicalTaskEvidence == "" {
		f.canonicalTaskEvidence = taskEvidence
		if !strings.Contains(prompt, taskEvidence) {
			panic("initial prompt omitted canonical task evidence path")
		}
	}
	reviewEvidence := func(n int) string { return reviewPath(f.root, selectedRoadmap, "APP-002", n) }
	var result string
	switch step {
	case 0:
		if s.Role != "reagent" {
			panic("expected reagent selection")
		}
		if f.blocker {
			result = flowResult("decision_required", "Need a mode", "", "", nil, &codexapp.RoleQuestion{Text: "Which mode?"})
			break
		}
		gitTest(f.repo, "switch", "-qc", "task/APP-002")
		if err := os.WriteFile(filepath.Join(f.repo, "feature.txt"), []byte("initial\n"), 0600); err != nil {
			panic(err)
		}
		gitTest(f.repo, "add", "feature.txt")
		gitTest(f.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "initial")
		f.writeTaskEvidence(taskEvidence)
		result = flowResult("ready_for_review", "Initial implementation", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
	case 1:
		if f.blocker {
			if s.Role != "reagent" || !strings.Contains(prompt, "Use safe mode") {
				panic("blocker answer was not routed to reagent")
			}
			gitTest(f.repo, "switch", "-qc", "task/APP-002")
			if err := os.WriteFile(filepath.Join(f.repo, "feature.txt"), []byte("answered\n"), 0600); err != nil {
				panic(err)
			}
			gitTest(f.repo, "add", "feature.txt")
			gitTest(f.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "answered")
			f.writeTaskEvidence(taskEvidence)
			result = flowResult("ready_for_review", "Answered implementation", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
			break
		}
		if f.reviewBlocker {
			result = flowResult("decision_required", "Need review input", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, &codexapp.RoleQuestion{Text: "Which review mode?"})
			break
		}
		if s.Role != "iragent" {
			panic("expected review")
		}
		writeEvidence(reviewEvidence(1))
		result = flowResult("changes_requested", "One correction needed", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), []string{"Update feature text"}, nil)
	case 2:
		if f.blocker {
			if s.Role != "iragent" {
				panic("expected review after answer")
			}
			writeEvidence(reviewEvidence(1))
			result = flowResult("approved", "Approved after answer", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
			break
		}
		if f.reviewBlocker {
			if s.Role != "iragent" || !strings.Contains(prompt, "Use strict review") {
				panic("reviewer answer was not routed")
			}
			writeEvidence(reviewEvidence(1))
			result = flowResult("approved", "Approved after review answer", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
			break
		}
		if s.Role != "reagent" || !strings.Contains(prompt, "Update feature text") || !strings.Contains(prompt, reviewEvidence(1)) {
			panic("correction context missing")
		}
		if err := os.WriteFile(filepath.Join(f.repo, "feature.txt"), []byte("corrected\n"), 0600); err != nil {
			panic(err)
		}
		gitTest(f.repo, "add", "feature.txt")
		gitTest(f.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "corrected")
		f.writeTaskEvidence(taskEvidence)
		result = flowResult("ready_for_review", "Corrected candidate", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
	case 3:
		if s.Role != "iragent" {
			panic("expected reassessment")
		}
		if f.thirdReviewAlias != "" {
			writeEvidence(reviewEvidence(2))
			result = flowResult("changes_requested", "Another correction needed", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), []string{"Revise feature again"}, nil)
			break
		}
		if f.staleReviewEvidence {
			body, _ := json.Marshal(map[string]any{"disposition": "approved", "summary": "Claimed reassessment", "task_id": "APP-002", "candidate": gitTest(f.repo, "rev-parse", "HEAD"), "findings": nil, "evidence": reviewEvidence(1), "question": nil})
			result = string(body)
			break
		}
		if f.linkedReviewEvidence {
			if err := os.Symlink(reviewEvidence(1), reviewEvidence(2)); err != nil {
				panic(err)
			}
			result = flowResult("approved", "Claimed linked reassessment", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
			break
		}
		writeEvidence(reviewEvidence(2))
		result = flowResult("approved", "Corrected candidate approved", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
	case 4:
		if f.thirdReviewAlias != "" {
			if s.Role != "reagent" {
				panic("expected second correction")
			}
			if err := os.WriteFile(filepath.Join(f.repo, "feature.txt"), []byte("corrected again\n"), 0600); err != nil {
				panic(err)
			}
			gitTest(f.repo, "add", "feature.txt")
			gitTest(f.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "corrected again")
			f.writeTaskEvidence(taskEvidence)
			result = flowResult("ready_for_review", "Second corrected candidate", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
			break
		}
		if s.Role != "reagent" {
			panic("expected integration reagent")
		}
		candidate := gitTest(f.repo, "rev-parse", "HEAD")
		if !strings.Contains(prompt, candidate) {
			panic("integration prompt omitted approved commit")
		}
		if f.integrationFailure {
			result = flowResult("integration_failed", "Parent branch moved; no integration", "APP-002", candidate, nil, nil)
			break
		}
		base := gitTest(f.repo, "rev-parse", "main")
		gitTest(f.repo, "update-ref", "refs/heads/main", candidate, base)
		gitTest(f.repo, "switch", "main")
		result = flowResult("integrated", "Integrated locally", "APP-002", candidate, nil, nil)
	case 5:
		if f.thirdReviewAlias == "" || s.Role != "iragent" {
			panic("unexpected third review")
		}
		var err error
		if f.thirdReviewAlias == "symlink" {
			err = os.Symlink(reviewEvidence(1), reviewEvidence(3))
		} else {
			err = os.Link(reviewEvidence(1), reviewEvidence(3))
		}
		if err != nil {
			panic(err)
		}
		result = flowResult("approved", "Claimed third assessment", "APP-002", gitTest(f.repo, "rev-parse", "HEAD"), nil, nil)
	default:
		panic("unexpected extra turn")
	}
	return codexapp.TurnOutcome{ThreadID: id, TurnID: fmt.Sprintf("turn-%d", step+1), Status: "completed", FinalText: result}, nil
}
func (f *flowRunner) writeTaskEvidence(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte("task checkpoint self-reference: "+f.canonicalTaskEvidence+"\n"), 0600); err != nil {
		panic(err)
	}
}
func testFlow(t *testing.T, options Options, f *flowRunner) (State, error) {
	t.Helper()
	return Run(context.Background(), options, func(context.Context, string, io.Writer) (Runner, error) { return f, nil })
}
func TestRequestedChangesCorrectionReassessmentApprovalIntegration(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	f := &flowRunner{repo: repo, root: dir}
	o := Options{Repository: repo, Root: root}
	s, err := testFlow(t, o, f)
	if err != nil {
		t.Fatal(err)
	}
	if s.Phase != "awaiting_approval" || s.Assessments != 2 || s.Attempts != 4 || s.ApprovedCommit != s.Candidate || s.ReagentSummary != "Corrected candidate" || s.ReviewSummary != "Corrected candidate approved" || s.ReviewEvidence != reviewPath(dir, s.Roadmap, "APP-002", 2) {
		t.Fatalf("approval boundary: %+v", s)
	}
	if f.starts != 2 || f.resumes != 2 {
		t.Fatalf("roles were not reused: starts=%d resumes=%d", f.starts, f.resumes)
	}
	if _, err := testFlow(t, Options{Repository: repo, Root: root, Approve: "wrong"}, f); err == nil || f.turns != 4 {
		t.Fatalf("stale approval launched agent: %v", err)
	}
	candidate := s.Candidate
	s, err = testFlow(t, Options{Repository: repo, Root: root, Approve: candidate}, f)
	if err != nil {
		t.Fatal(err)
	}
	if s.Phase != "completed" || s.AuthorizedCommit != candidate || s.Attempts != 5 || f.turns != 5 || s.CompletionRecord == "" || s.CompletedAt.IsZero() || gitTest(repo, "rev-parse", "main") != candidate || gitTest(repo, "branch", "--show-current") != "main" {
		t.Fatalf("integration result: %+v", s)
	}
	if s.Evidence != f.canonicalTaskEvidence {
		t.Fatalf("task evidence path changed across correction and completion: initial=%s final=%s", f.canonicalTaskEvidence, s.Evidence)
	}
	body, err := os.ReadFile(f.canonicalTaskEvidence)
	if err != nil || !strings.Contains(string(body), f.canonicalTaskEvidence) {
		t.Fatalf("self-referencing task checkpoint was not retained: %q %v", body, err)
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Phase != "completed" || status.Candidate != candidate || status.CompletionRecord != s.CompletionRecord {
		t.Fatalf("completed status: %+v %v", status, err)
	}
}

type nextTaskRunner struct {
	repo, root string
	turns      int
}

func (f *nextTaskRunner) Models(context.Context) ([]codexapp.Model, error) { return model(), nil }
func (f *nextTaskRunner) StartThread(_ context.Context, _ string, s codexapp.RoleSettings, _ []codexapp.ToolSpec) (codexapp.Thread, error) {
	return codexapp.Thread{ID: s.Role + "-next"}, nil
}
func (f *nextTaskRunner) ResumeThread(_ context.Context, id string, _ bool, _ codexapp.RoleSettings) (codexapp.Thread, error) {
	return codexapp.Thread{ID: id}, nil
}
func (f *nextTaskRunner) Stop(context.Context, string, string) stop.Result {
	return stop.Result{Status: "stopped_safely"}
}
func (f *nextTaskRunner) Close() error { return nil }
func (f *nextTaskRunner) RunRoleTurn(_ context.Context, id, prompt string, s codexapp.RoleSettings, _ func(codexapp.Event)) (codexapp.TurnOutcome, error) {
	f.turns++
	if s.Role == "reagent" {
		gitTest(f.repo, "switch", "-qc", "task/APP-003")
		if err := os.WriteFile(filepath.Join(f.repo, "next.txt"), []byte("next\n"), 0600); err != nil {
			return codexapp.TurnOutcome{}, err
		}
		gitTest(f.repo, "add", "next.txt")
		gitTest(f.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "next task")
		writeEvidence(taskEvidencePath(f.root, selectedRoadmapInPrompt(prompt), "APP-003"))
	} else {
		writeEvidence(reviewPath(f.root, selectedRoadmapInPrompt(prompt), "APP-003", 1))
	}
	candidate := gitTest(f.repo, "rev-parse", "HEAD")
	disposition, summary := "ready_for_review", "Next candidate"
	if s.Role == "iragent" {
		disposition, summary = "approved", "Next candidate approved"
	}
	result := flowResult(disposition, summary, "APP-003", candidate, nil, nil)
	return codexapp.TurnOutcome{ThreadID: id, TurnID: fmt.Sprintf("next-%d", f.turns), Status: "completed", FinalText: result}, nil
}

func TestCompletedRunReleasesStateForNextTaskAtDescendant(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	first := &flowRunner{repo: repo, root: dir}
	s, err := testFlow(t, Options{Repository: repo, Root: root}, first)
	if err != nil || s.Phase != "awaiting_approval" {
		t.Fatalf("first approval: %+v %v", s, err)
	}
	s, err = testFlow(t, Options{Repository: repo, Root: root, Approve: s.Candidate}, first)
	if err != nil || s.Phase != "completed" {
		t.Fatalf("first completion: %+v %v", s, err)
	}
	completion := s.CompletionRecord
	oldCandidate := s.Candidate
	recorded, err := os.ReadFile(completion)
	if err != nil {
		t.Fatal(err)
	}
	interrupted := s
	interrupted.Phase = "integrated"
	interrupted.CompletionRecord = ""
	interrupted.CompletedAt = time.Time{}
	if err := save(dir, interrupted); err != nil {
		t.Fatal(err)
	}
	s, err = Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) {
		t.Fatal("completion retry must not open a provider")
		return nil, nil
	})
	if err != nil || s.Phase != "completed" || s.CompletionRecord != completion || first.turns != 5 {
		t.Fatalf("idempotent completion retry: %+v %v turns=%d", s, err, first.turns)
	}
	recordedAfterRetry, err := os.ReadFile(completion)
	if err != nil || string(recordedAfterRetry) != string(recorded) {
		t.Fatalf("completion retry changed history: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "operator.md"), []byte("operator docs\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(repo, "add", "operator.md")
	gitTest(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "operator docs")
	descendant := gitTest(repo, "rev-parse", "HEAD")

	next := &nextTaskRunner{repo: repo, root: dir}
	s, err = Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return next, nil })
	if err != nil || s.Phase != "awaiting_approval" || s.TaskID != "APP-003" || s.Base != descendant || s.Attempts != 2 || s.Assessments != 1 || s.MaxAttempts != 12 || next.turns != 2 {
		t.Fatalf("next task: %+v %v turns=%d", s, err, next.turns)
	}
	data, err := os.ReadFile(completion)
	if err != nil || !strings.Contains(string(data), oldCandidate) || !strings.Contains(string(data), `"phase": "completed"`) {
		t.Fatalf("prior completion was not retained: %s %v", data, err)
	}
}

type duplicateTaskRunner struct {
	repo, root, branch, file, marker string
	turns                            int
}

func (r *duplicateTaskRunner) Models(context.Context) ([]codexapp.Model, error) { return model(), nil }
func (r *duplicateTaskRunner) StartThread(_ context.Context, _ string, s codexapp.RoleSettings, _ []codexapp.ToolSpec) (codexapp.Thread, error) {
	return codexapp.Thread{ID: s.Role + "-" + r.marker}, nil
}
func (r *duplicateTaskRunner) ResumeThread(_ context.Context, id string, _ bool, _ codexapp.RoleSettings) (codexapp.Thread, error) {
	return codexapp.Thread{ID: id}, nil
}
func (r *duplicateTaskRunner) Stop(context.Context, string, string) stop.Result {
	return stop.Result{Status: "stopped_safely"}
}
func (r *duplicateTaskRunner) Close() error { return nil }
func (r *duplicateTaskRunner) RunRoleTurn(_ context.Context, id, prompt string, s codexapp.RoleSettings, _ func(codexapp.Event)) (codexapp.TurnOutcome, error) {
	r.turns++
	selectedRoadmap := selectedRoadmapInPrompt(prompt)
	disposition, summary := "ready_for_review", r.marker+" candidate"
	if r.turns == 1 {
		gitTest(r.repo, "switch", "-qc", r.branch)
		if err := os.WriteFile(filepath.Join(r.repo, r.file), []byte(r.marker+"\n"), 0600); err != nil {
			return codexapp.TurnOutcome{}, err
		}
		gitTest(r.repo, "add", r.file)
		gitTest(r.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", r.marker+" candidate")
		path := taskEvidencePath(r.root, selectedRoadmap, "APP-002")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return codexapp.TurnOutcome{}, err
		}
		if err := os.WriteFile(path, []byte(r.marker+" task evidence\n"), 0600); err != nil {
			return codexapp.TurnOutcome{}, err
		}
	} else if r.turns == 2 {
		disposition, summary = "approved", r.marker+" approved"
		path := reviewPath(r.root, selectedRoadmap, "APP-002", 1)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return codexapp.TurnOutcome{}, err
		}
		if err := os.WriteFile(path, []byte(r.marker+" review evidence\n"), 0600); err != nil {
			return codexapp.TurnOutcome{}, err
		}
	} else {
		disposition, summary = "integrated", r.marker+" integrated"
		candidate := gitTest(r.repo, "rev-parse", "HEAD")
		base := gitTest(r.repo, "rev-parse", "main")
		gitTest(r.repo, "update-ref", "refs/heads/main", candidate, base)
		gitTest(r.repo, "switch", "main")
	}
	candidate := gitTest(r.repo, "rev-parse", r.branch)
	result := flowResult(disposition, summary, "APP-002", candidate, nil, nil)
	return codexapp.TurnOutcome{ThreadID: id, TurnID: fmt.Sprintf("%s-%d", r.marker, r.turns), Status: "completed", FinalText: result}, nil
}

func TestSequentialRoadmapsKeepDuplicateTaskEvidenceDistinct(t *testing.T) {
	repo := testRepo(t)
	rootRoadmap := filepath.Join(repo, "roadmap.md")
	roadmapBody := "## APP-002 — Same task identity\n\n- Kind: task\n- Status: ready\n- Priority: high\n- Parent: none\n- Depends on: none\n"
	if err := os.WriteFile(rootRoadmap, []byte(roadmapBody), 0600); err != nil {
		t.Fatal(err)
	}
	deployDir := filepath.Join(repo, "deploy")
	if err := os.MkdirAll(deployDir, 0700); err != nil {
		t.Fatal(err)
	}
	deployRoadmap := filepath.Join(deployDir, "roadmap.md")
	if err := os.WriteFile(deployRoadmap, []byte(roadmapBody), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(repo, "add", ".")
	gitTest(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "two roadmaps")
	storageRoot := t.TempDir()
	dir, err := storage(repo, storageRoot)
	if err != nil {
		t.Fatal(err)
	}

	first := &duplicateTaskRunner{repo: repo, root: dir, branch: "task/root-app-002", file: "root-feature.txt", marker: "root"}
	s, err := Run(context.Background(), Options{Repository: repo, Root: storageRoot, Roadmap: rootRoadmap}, func(context.Context, string, io.Writer) (Runner, error) { return first, nil })
	if err != nil || s.Phase != "awaiting_approval" {
		t.Fatalf("first roadmap approval: %+v %v", s, err)
	}
	s, err = Run(context.Background(), Options{Repository: repo, Root: storageRoot, Approve: s.Candidate}, func(context.Context, string, io.Writer) (Runner, error) { return first, nil })
	if err != nil || s.Phase != "completed" {
		t.Fatalf("first roadmap completion: %+v %v", s, err)
	}
	firstTask, firstReview := s.Evidence, s.ReviewEvidence
	firstTaskData, err := os.ReadFile(firstTask)
	if err != nil {
		t.Fatal(err)
	}
	firstReviewData, err := os.ReadFile(firstReview)
	if err != nil {
		t.Fatal(err)
	}

	second := &duplicateTaskRunner{repo: repo, root: dir, branch: "task/deploy-app-002", file: "deploy-feature.txt", marker: "deploy"}
	s, err = Run(context.Background(), Options{Repository: repo, Root: storageRoot, Roadmap: deployRoadmap}, func(context.Context, string, io.Writer) (Runner, error) { return second, nil })
	if err != nil || s.Phase != "awaiting_approval" {
		t.Fatalf("second roadmap approval: %+v %v", s, err)
	}
	s, err = Run(context.Background(), Options{Repository: repo, Root: storageRoot, Approve: s.Candidate}, func(context.Context, string, io.Writer) (Runner, error) { return second, nil })
	if err != nil || s.Phase != "completed" {
		t.Fatalf("second roadmap completion: %+v %v", s, err)
	}
	if firstTask == s.Evidence || firstReview == s.ReviewEvidence || filepath.Dir(firstTask) == filepath.Dir(s.Evidence) {
		t.Fatalf("duplicate task IDs shared evidence: first=%s/%s second=%s/%s", firstTask, firstReview, s.Evidence, s.ReviewEvidence)
	}
	if current, readErr := os.ReadFile(firstTask); readErr != nil || string(current) != string(firstTaskData) {
		t.Fatalf("second task replaced first task evidence: %q %v", current, readErr)
	}
	if current, readErr := os.ReadFile(firstReview); readErr != nil || string(current) != string(firstReviewData) {
		t.Fatalf("second task replaced first review evidence: %q %v", current, readErr)
	}
	if data, readErr := os.ReadFile(s.Evidence); readErr != nil || !strings.Contains(string(data), "deploy task evidence") {
		t.Fatalf("second task evidence missing: %q %v", data, readErr)
	}
	if data, readErr := os.ReadFile(s.ReviewEvidence); readErr != nil || !strings.Contains(string(data), "deploy review evidence") {
		t.Fatalf("second review evidence missing: %q %v", data, readErr)
	}
}

func TestCompletionRecordFailureRetainsRetryableIntegratedState(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	f := &flowRunner{repo: repo, root: dir}
	s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
	if err != nil || s.Phase != "awaiting_approval" {
		t.Fatalf("approval: %+v %v", s, err)
	}
	receipts := filepath.Join(s.TaskDirectory, "receipts")
	if err := os.WriteFile(receipts, []byte("blocks completion directory\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = testFlow(t, Options{Repository: repo, Root: root, Approve: s.Candidate}, f)
	if err == nil || s.Phase != "integrated" || f.turns != 5 || !strings.Contains(s.LastError, "completion record maintenance failed") {
		t.Fatalf("maintenance failure: %+v %v", s, err)
	}
	if err := os.Remove(receipts); err != nil {
		t.Fatal(err)
	}
	s, err = testFlow(t, Options{Repository: repo, Root: root}, f)
	if err != nil || s.Phase != "completed" || f.turns != 5 || s.CompletionRecord == "" {
		t.Fatalf("maintenance retry: %+v %v turns=%d", s, err, f.turns)
	}
}
func TestBlockerAnswerContinuesSameTask(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	f := &flowRunner{repo: repo, root: dir, blocker: true}
	s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
	if err != nil || s.Phase != "blocked" || s.Question == nil || s.Question.Text != "Which mode?" || s.Attempts != 1 {
		t.Fatalf("blocker: %+v %v", s, err)
	}
	s, err = testFlow(t, Options{Repository: repo, Root: root, Answer: "Use safe mode"}, f)
	if err != nil || s.Phase != "awaiting_approval" || s.Attempts != 3 || s.Assessments != 1 || s.TaskID != "APP-002" || f.starts != 2 || f.resumes != 1 {
		t.Fatalf("answer routing: %+v %v", s, err)
	}
	if s.Evidence != f.canonicalTaskEvidence {
		t.Fatalf("blocker answer changed task evidence path: initial=%s final=%s", f.canonicalTaskEvidence, s.Evidence)
	}
	if body, err := os.ReadFile(f.canonicalTaskEvidence); err != nil || !strings.Contains(string(body), f.canonicalTaskEvidence) {
		t.Fatalf("blocker checkpoint self-reference was not retained: %q %v", body, err)
	}
}
func TestSessionReplacementKeepsCountsAndContext(t *testing.T) {
	for _, role := range []string{"reagent", "iragent"} {
		t.Run(role, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			dir, err := storage(repo, root)
			if err != nil {
				t.Fatal(err)
			}
			f := &flowRunner{repo: repo, root: dir, replacementRole: role}
			s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
			if err != nil || s.Phase != "awaiting_approval" || s.Attempts != 4 || s.Assessments != 2 || f.starts != 3 || !f.replacementUsed {
				t.Fatalf("replacement: %+v %v starts=%d", s, err, f.starts)
			}
			step := 2
			if role == "iragent" {
				step = 3
			}
			if !strings.Contains(f.prompts[step], s.Evidence) || !strings.Contains(f.prompts[step], s.TaskID) {
				t.Fatal("replacement prompt lacked task and evidence context")
			}
		})
	}
}
func TestCompletedReviewBoundaryContinuesAfterLaunchFailure(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	f := &flowRunner{repo: repo, root: dir, replacementRole: "reagent", failReplacementStart: true}
	s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
	if err == nil || s.Phase != "correcting" || s.Assessments != 1 || s.Attempts != 2 || f.turns != 2 {
		t.Fatalf("completed review boundary: %+v %v", s, err)
	}
	s, err = testFlow(t, Options{Repository: repo, Root: root}, f)
	if err != nil || s.Phase != "awaiting_approval" || s.Assessments != 2 || s.Attempts != 4 || f.turns != 4 {
		t.Fatalf("continued review cycle: %+v %v", s, err)
	}
}
func TestReassessmentRequiresDistinctCurrentReviewFile(t *testing.T) {
	for _, tc := range []struct {
		name   string
		linked bool
	}{
		{"old reported path", false},
		{"current path linked to old file", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			dir, err := storage(repo, root)
			if err != nil {
				t.Fatal(err)
			}
			f := &flowRunner{repo: repo, root: dir, staleReviewEvidence: !tc.linked, linkedReviewEvidence: tc.linked}
			s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
			if err == nil || s.Phase != "invalid_result" || s.Assessments != 1 || s.ApprovedCommit != "" || f.turns != 4 {
				t.Fatalf("stale reassessment accepted: %+v %v", s, err)
			}
		})
	}
}
func TestThirdAssessmentCannotReuseFirstFile(t *testing.T) {
	for _, alias := range []string{"symlink", "hardlink"} {
		t.Run(alias, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			dir, err := storage(repo, root)
			if err != nil {
				t.Fatal(err)
			}
			f := &flowRunner{repo: repo, root: dir, thirdReviewAlias: alias}
			s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
			if err == nil || s.Phase != "invalid_result" || s.Assessments != 2 || s.ApprovedCommit != "" || f.turns != 6 {
				t.Fatalf("nonadjacent review reuse accepted: %+v %v", s, err)
			}
		})
	}
}
func TestApprovedReviewWithNoIntegrationInvocationStopsBeforeApproval(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	nominal := &fakeRunner{repo: repo, evidenceDir: dir, models: model(), output: []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE"), result("approved", "Approved", "APP-002", "CANDIDATE")}}
	open := func(context.Context, string, io.Writer) (Runner, error) { return nominal, nil }
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, MaxAttempts: 2}, open)
	if err != nil || s.Phase != "limit_exhausted" || s.Verdict != "approved" || s.ApprovedCommit != s.Candidate || s.Attempts != 2 || !strings.Contains(s.LastError, "no integration turn") {
		t.Fatalf("exhausted approval boundary: %+v %v", s, err)
	}
	s, err = Run(context.Background(), Options{Repository: repo, Root: root, Approve: s.ApprovedCommit}, open)
	if err == nil || s.Phase != "limit_exhausted" || nominal.turns != 2 {
		t.Fatalf("approval consumed exhausted budget: %+v %v", s, err)
	}
}
func TestReviewerBlockerAnswerReturnsToReviewer(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	f := &flowRunner{repo: repo, root: dir, reviewBlocker: true}
	s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
	if err != nil || s.Phase != "blocked" || s.QuestionRole != "iragent" || s.Attempts != 2 {
		t.Fatalf("review blocker: %+v %v", s, err)
	}
	s, err = testFlow(t, Options{Repository: repo, Root: root, Answer: "Use strict review"}, f)
	if err != nil || s.Phase != "awaiting_approval" || s.Assessments != 1 || s.Attempts != 3 || f.starts != 2 || f.resumes != 1 {
		t.Fatalf("review answer: %+v %v", s, err)
	}
}
func TestIntegrationFailureIsAgentReported(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	f := &flowRunner{repo: repo, root: dir, integrationFailure: true}
	s, err := testFlow(t, Options{Repository: repo, Root: root}, f)
	if err != nil {
		t.Fatal(err)
	}
	candidate := s.Candidate
	s, err = testFlow(t, Options{Repository: repo, Root: root, Approve: candidate}, f)
	if err != nil || s.Phase != "integration_failed" || s.Summary != "Parent branch moved; no integration" || s.Attempts != 5 || gitTest(repo, "rev-parse", "main") == candidate {
		t.Fatalf("integration failure: %+v %v", s, err)
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Phase != "integration_failed" || status.CompletionRecord != "" {
		t.Fatalf("failed integration released active state: %+v %v", status, err)
	}
}
func TestAssessmentAndInvocationLimitsDoNotReset(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		maxAttempts, maxAssessments, wantTurns int
	}{{"assessments", 12, 1, 2}, {"invocations", 3, 3, 3}} {
		t.Run(tc.name, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			dir, err := storage(repo, root)
			if err != nil {
				t.Fatal(err)
			}
			f := &flowRunner{repo: repo, root: dir}
			s, err := testFlow(t, Options{Repository: repo, Root: root, MaxAttempts: tc.maxAttempts, MaxAssessments: tc.maxAssessments}, f)
			if err != nil || s.Phase != "limit_exhausted" || f.turns != tc.wantTurns || s.Attempts != tc.wantTurns {
				t.Fatalf("limits: %+v %v turns=%d", s, err, f.turns)
			}
			prior := s.Attempts
			s, err = testFlow(t, Options{Repository: repo, Root: root}, f)
			if err != nil || s.Attempts != prior || f.turns != tc.wantTurns {
				t.Fatalf("limit reset: %+v %v", s, err)
			}
		})
	}
}
