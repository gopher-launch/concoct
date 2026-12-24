package handoff

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gopher-launch/concoct/internal/codexapp"
)

func TestExternalRootMustRemainOutsideRepository(t *testing.T) {
	repo := t.TempDir()
	if _, err := externalRoot(repo, filepath.Join(repo, ".concoct")); err == nil || !strings.Contains(err.Error(), "must be outside") {
		t.Fatalf("nested custom root accepted: %v", err)
	}
	aliasParent := t.TempDir()
	alias := filepath.Join(aliasParent, "repository-link")
	if err := os.Symlink(repo, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := externalRoot(repo, filepath.Join(alias, "not-created-yet")); err == nil || !strings.Contains(err.Error(), "must be outside") {
		t.Fatalf("symlinked nested custom root accepted: %v", err)
	}
	external := filepath.Join(t.TempDir(), "custom", "not-created-yet")
	resolved, err := externalRoot(repo, external)
	if err != nil || resolved != external {
		t.Fatalf("external custom root rejected or changed unexpectedly: %s %v", resolved, err)
	}
	realExternal := t.TempDir()
	externalAlias := filepath.Join(t.TempDir(), "external-link")
	if err := os.Symlink(realExternal, externalAlias); err != nil {
		t.Fatal(err)
	}
	preserved, err := externalRoot(repo, externalAlias)
	if err != nil || preserved != externalAlias {
		t.Fatalf("external symlink spelling was not preserved: %s %v", preserved, err)
	}
}

func TestArtifactProjectsDistinguishSameBasenameAndPersistIdentity(t *testing.T) {
	root := t.TempDir()
	firstIndex := filepath.Join(root, "repos", "first")
	secondIndex := filepath.Join(root, "repos", "second")
	for _, dir := range []string{firstIndex, secondIndex} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	firstRepo := filepath.Join(root, "one", "project")
	secondRepo := filepath.Join(root, "two", "project")
	first, firstDir, err := ensureProject(firstIndex, root, firstRepo, filepath.Join(firstRepo, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	second, secondDir, err := ensureProject(secondIndex, root, secondRepo, filepath.Join(secondRepo, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if firstDir == secondDir || first.ID == second.ID || !strings.Contains(filepath.Base(firstDir), "project--") || !strings.Contains(filepath.Base(secondDir), "project--") {
		t.Fatalf("same-name projects collided: %s %s", firstDir, secondDir)
	}
	_, firstTask, err := ensureTask(State{ProjectID: first.ID, ProjectDirectory: firstDir, Roadmap: filepath.Join(firstRepo, "roadmap.md")}, "APP-002")
	if err != nil {
		t.Fatal(err)
	}
	_, secondTask, err := ensureTask(State{ProjectID: second.ID, ProjectDirectory: secondDir, Roadmap: filepath.Join(secondRepo, "roadmap.md")}, "APP-002")
	if err != nil || firstTask == secondTask {
		t.Fatalf("identical task IDs in different repositories collided: %s %s %v", firstTask, secondTask, err)
	}
	reopened, reopenedDir, err := ensureProject(firstIndex, root, firstRepo, filepath.Join(firstRepo, ".git"))
	if err != nil || reopened.ID != first.ID || reopenedDir != firstDir {
		t.Fatalf("project identity was not stable: %+v %s %v", reopened, reopenedDir, err)
	}
}

func TestArtifactTasksSeparateProjectsRoadmapsRunsAndUnsafeLabels(t *testing.T) {
	root := t.TempDir()
	project := projectMetadata{ID: "project-id"}
	projectDir := filepath.Join(root, "projects", "demo--project-id")
	if err := os.MkdirAll(projectDir, 0700); err != nil {
		t.Fatal(err)
	}
	first := State{ProjectID: project.ID, ProjectDirectory: projectDir, Roadmap: "/repo/roadmap.md"}
	_, unsafeDir, err := ensureTask(first, "../../Same ID")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(unsafeDir, filepath.Join(projectDir, "tasks")+string(filepath.Separator)) || strings.Contains(filepath.Base(unsafeDir), "..") {
		t.Fatalf("unsafe task escaped or retained traversal: %s", unsafeDir)
	}
	_, otherRoadmapDir, err := ensureTask(State{ProjectID: project.ID, ProjectDirectory: projectDir, Roadmap: "/repo/other.md"}, "../../Same ID")
	if err != nil || otherRoadmapDir == unsafeDir {
		t.Fatalf("duplicate task ID across roadmaps collided: %s %s %v", unsafeDir, otherRoadmapDir, err)
	}
	runOne, err := allocateRun(project, projectDir, "/repo", first.Roadmap)
	if err != nil {
		t.Fatal(err)
	}
	runTwo, err := allocateRun(project, projectDir, "/repo", first.Roadmap)
	if err != nil || runOne.RunDirectory == runTwo.RunDirectory || runOne.RunID == runTwo.RunID {
		t.Fatalf("repeated runs collided: %+v %+v %v", runOne, runTwo, err)
	}
	for _, run := range []*State{&runOne, &runTwo} {
		run.Roadmap = first.Roadmap
		if err := os.WriteFile(filepath.Join(run.RunDirectory, "evidence", "task.md"), []byte(run.RunID), 0600); err != nil {
			t.Fatal(err)
		}
		if err := associateRun(run, "APP-002"); err != nil {
			t.Fatal(err)
		}
	}
	if runOne.TaskDirectory != runTwo.TaskDirectory || runOne.RunDirectory == runTwo.RunDirectory {
		t.Fatalf("repeated task executions did not share only the task container: %+v %+v", runOne, runTwo)
	}
	for _, run := range []State{runOne, runTwo} {
		if body, err := os.ReadFile(filepath.Join(run.RunDirectory, "evidence", "task.md")); err != nil || string(body) != run.RunID {
			t.Fatalf("run evidence was not retained independently: %q %v", body, err)
		}
	}
}

func TestInvocationNamesUseUTCNanosecondsAndDeterministicCollisionSuffix(t *testing.T) {
	oldNow := artifactNow
	artifactNow = func() time.Time { return time.Date(2026, 11, 28, 8, 9, 10, 123, time.FixedZone("local", -8*60*60)) }
	t.Cleanup(func() { artifactNow = oldNow })
	runDir := t.TempDir()
	var first, second string
	var firstErr, secondErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); first, firstErr = allocateInvocation(runDir) }()
	go func() { defer wg.Done(); second, secondErr = allocateInvocation(runDir) }()
	wg.Wait()
	if firstErr != nil || secondErr != nil {
		t.Fatalf("simultaneous allocation failed: %v %v", firstErr, secondErr)
	}
	if first > second {
		first, second = second, first
	}
	if filepath.Base(first) != "20261128T160910.000000123Z" || filepath.Base(second) != "20261128T160910.000000123Z--001" {
		t.Fatalf("unexpected invocation names: %s %s", first, second)
	}
}

func TestSelectionArtifactsAssociateWithTaskAndNoWorkStaysTaskless(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "projects", "demo--project")
	if err := os.MkdirAll(projectDir, 0700); err != nil {
		t.Fatal(err)
	}
	project := projectMetadata{ID: "project", Repository: "/repo"}
	selected, err := allocateRun(project, projectDir, "/repo", "/repo/roadmap.md")
	if err != nil {
		t.Fatal(err)
	}
	selected.Roadmap = "/repo/roadmap.md"
	if err := os.WriteFile(filepath.Join(selected.RunDirectory, "evidence", "task.md"), []byte("evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	invocation, err := allocateInvocation(selected.RunDirectory)
	if err != nil {
		t.Fatal(err)
	}
	selected.InvocationDirectory = invocation
	selected.Diagnostics = filepath.Join(invocation, "provider.log")
	selected.LastResult = &codexapp.RoleResult{Evidence: filepath.Join(selected.RunDirectory, "evidence", "task.md")}
	selected.Recoveries = []Recovery{{Diagnostic: selected.Diagnostics, ArchivedEvidence: filepath.Join(selected.RunDirectory, "evidence", "partial.md"), AdditionalArchives: []string{filepath.Join(selected.RunDirectory, "evidence", "retry.md")}}}
	if err := os.WriteFile(selected.Diagnostics, []byte("diagnostic"), 0600); err != nil {
		t.Fatal(err)
	}
	oldSelection := selected.RunDirectory
	if err := associateRun(&selected, "TASK/../unsafe"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(selected.RunDirectory, "evidence", "task.md"), selected.Diagnostics, filepath.Join(selected.RunDirectory, "run.json")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("associated artifact missing at %s: %v", path, err)
		}
	}
	for _, path := range []string{selected.LastResult.Evidence, selected.Recoveries[0].Diagnostic, selected.Recoveries[0].ArchivedEvidence, selected.Recoveries[0].AdditionalArchives[0]} {
		if !strings.HasPrefix(path, selected.RunDirectory+string(filepath.Separator)) {
			t.Fatalf("persisted artifact path was not associated with selected run: %s", path)
		}
	}
	if _, err := os.Stat(oldSelection); err != nil {
		t.Fatalf("canonical selection run was moved: %v", err)
	}
	reference := filepath.Join(selected.TaskDirectory, "runs", "run--"+selected.RunID)
	target, err := os.Readlink(reference)
	if err != nil || target != selected.RunDirectory {
		t.Fatalf("task run reference does not preserve canonical location: %q %v", target, err)
	}

	noWork, err := allocateRun(project, projectDir, "/repo", "/repo/roadmap.md")
	if err != nil {
		t.Fatal(err)
	}
	if noWork.TaskDirectory != "" || !strings.Contains(noWork.RunDirectory, string(filepath.Separator)+"selections"+string(filepath.Separator)) {
		t.Fatalf("taskless selection invented task identity: %+v", noWork)
	}
}

func TestLegacyActiveRecordRetainsItsRecordedEvidenceNamespace(t *testing.T) {
	dir := t.TempDir()
	roadmap := "/repo/roadmap.md"
	legacy := State{Repository: "/repo", Roadmap: roadmap, TaskID: "APP-002", Phase: "reviewing"}
	if err := save(dir, legacy); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "evidence", "roadmap-"+shaPath(roadmap), "APP-002")
	if got := evidenceDirectory(dir, roadmap, "APP-002"); got != want {
		t.Fatalf("legacy evidence path changed: got %s want %s", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "project.json")); !os.IsNotExist(err) {
		t.Fatalf("reading a legacy record unexpectedly allocated a project: %v", err)
	}
}
