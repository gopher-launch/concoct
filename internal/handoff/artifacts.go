package handoff

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

var artifactNow = time.Now

type projectMetadata struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Repository string `json:"repository"`
	GitCommon  string `json:"git_common_directory"`
}

type taskMetadata struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	TaskID  string `json:"task_id"`
	Roadmap string `json:"roadmap"`
	Project string `json:"project_id"`
}

type runMetadata struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project_id"`
	TaskID     string `json:"task_id,omitempty"`
	Roadmap    string `json:"roadmap"`
	Repository string `json:"repository"`
	CreatedAt  string `json:"created_at"`
}

type projectIndex struct {
	ProjectDirectory string `json:"project_directory"`
}

func externalRoot(_ string, configured string) (string, error) {
	if configured == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		configured = filepath.Join(home, ".concoct")
	}
	return filepath.Abs(configured)
}

func randomID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func readableLabel(value, fallback string) string {
	value = strings.TrimSpace(value)
	var b strings.Builder
	dash := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
			dash = false
		} else {
			dash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	label := strings.Trim(b.String(), "-")
	if label == "" || label == "." || label == ".." {
		return fallback
	}
	return label
}

func writeMetadata(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(data, '\n'))
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func ensureProject(indexDir, root, repo, gitCommon string) (projectMetadata, string, error) {
	indexPath := filepath.Join(indexDir, "project.json")
	var index projectIndex
	if err := readJSON(indexPath, &index); err == nil {
		if !pathWithin(root, index.ProjectDirectory) {
			return projectMetadata{}, "", fmt.Errorf("project index points outside the configured root")
		}
		var meta projectMetadata
		if err := readJSON(filepath.Join(index.ProjectDirectory, "project.json"), &meta); err != nil {
			return meta, "", fmt.Errorf("read project metadata: %w", err)
		}
		if meta.Repository != repo || meta.GitCommon != gitCommon {
			return meta, "", fmt.Errorf("project metadata identity does not match repository")
		}
		return meta, index.ProjectDirectory, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return projectMetadata{}, "", err
	}
	label := readableLabel(filepath.Base(repo), "repository")
	projects := filepath.Join(root, "projects")
	if err := os.MkdirAll(projects, 0700); err != nil {
		return projectMetadata{}, "", err
	}
	var err error
	var id, dir string
	for {
		id, err = randomID()
		if err != nil {
			return projectMetadata{}, "", err
		}
		dir = filepath.Join(projects, label+"--"+id)
		if err = os.Mkdir(dir, 0700); err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return projectMetadata{}, "", err
		}
	}
	meta := projectMetadata{ID: id, Label: filepath.Base(repo), Repository: repo, GitCommon: gitCommon}
	if err := writeMetadata(filepath.Join(dir, "project.json"), meta); err != nil {
		return projectMetadata{}, "", err
	}
	if err := writeMetadata(indexPath, projectIndex{ProjectDirectory: dir}); err != nil {
		return projectMetadata{}, "", err
	}
	return meta, dir, nil
}

func allocateRun(project projectMetadata, projectDir, repo, roadmap string) (State, error) {
	selections := filepath.Join(projectDir, "selections")
	if err := os.MkdirAll(selections, 0700); err != nil {
		return State{}, err
	}
	var err error
	var id, selection string
	for {
		id, err = randomID()
		if err != nil {
			return State{}, err
		}
		selection = filepath.Join(selections, "run--"+id)
		if err = os.Mkdir(selection, 0700); err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return State{}, err
		}
	}
	if err := os.Mkdir(filepath.Join(selection, "evidence"), 0700); err != nil {
		return State{}, err
	}
	meta := runMetadata{ID: id, ProjectID: project.ID, Roadmap: roadmap, Repository: repo, CreatedAt: artifactNow().UTC().Format(time.RFC3339Nano)}
	if err := writeMetadata(filepath.Join(selection, "run.json"), meta); err != nil {
		return State{}, err
	}
	return State{ProjectID: project.ID, ProjectDirectory: projectDir, RunID: id, RunDirectory: selection}, nil
}

func findTask(projectDir, roadmap, taskID string) (taskMetadata, string, error) {
	entries, err := os.ReadDir(filepath.Join(projectDir, "tasks"))
	if errors.Is(err, os.ErrNotExist) {
		return taskMetadata{}, "", os.ErrNotExist
	}
	if err != nil {
		return taskMetadata{}, "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(projectDir, "tasks", entry.Name())
		var meta taskMetadata
		if err := readJSON(filepath.Join(dir, "task.json"), &meta); err != nil {
			return taskMetadata{}, "", fmt.Errorf("read task metadata %s: %w", dir, err)
		}
		if meta.Roadmap == roadmap && meta.TaskID == taskID {
			return meta, dir, nil
		}
	}
	return taskMetadata{}, "", os.ErrNotExist
}

func ensureTask(s State, taskID string) (taskMetadata, string, error) {
	if meta, dir, err := findTask(s.ProjectDirectory, s.Roadmap, taskID); err == nil {
		if meta.Project != s.ProjectID {
			return taskMetadata{}, "", fmt.Errorf("task metadata project identity does not match active project")
		}
		return meta, dir, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return taskMetadata{}, "", err
	}
	tasks := filepath.Join(s.ProjectDirectory, "tasks")
	if err := os.MkdirAll(tasks, 0700); err != nil {
		return taskMetadata{}, "", err
	}
	var err error
	var id, dir string
	for {
		id, err = randomID()
		if err != nil {
			return taskMetadata{}, "", err
		}
		dir = filepath.Join(tasks, readableLabel(taskID, "task")+"--"+id)
		if err = os.Mkdir(dir, 0700); err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return taskMetadata{}, "", err
		}
	}
	meta := taskMetadata{ID: id, Label: taskID, TaskID: taskID, Roadmap: s.Roadmap, Project: s.ProjectID}
	if err := writeMetadata(filepath.Join(dir, "task.json"), meta); err != nil {
		return taskMetadata{}, "", err
	}
	return meta, dir, nil
}

func associateRun(s *State, taskID string) error {
	if s.ProjectDirectory == "" || s.TaskDirectory != "" {
		return nil
	}
	task, taskDir, err := ensureTask(*s, taskID)
	if err != nil {
		return err
	}
	runDir := filepath.Join(taskDir, "runs", "run--"+s.RunID)
	if err := os.MkdirAll(filepath.Dir(runDir), 0700); err != nil {
		return err
	}
	if err := os.Rename(s.RunDirectory, runDir); err != nil {
		return err
	}
	old := s.RunDirectory
	s.TaskArtifactID, s.TaskDirectory, s.RunDirectory = task.ID, taskDir, runDir
	if strings.HasPrefix(s.InvocationDirectory, old+string(filepath.Separator)) {
		s.InvocationDirectory = runDir + strings.TrimPrefix(s.InvocationDirectory, old)
	}
	if strings.HasPrefix(s.Diagnostics, old+string(filepath.Separator)) {
		s.Diagnostics = runDir + strings.TrimPrefix(s.Diagnostics, old)
	}
	var meta runMetadata
	if err := readJSON(filepath.Join(runDir, "run.json"), &meta); err != nil {
		return err
	}
	meta.TaskID = taskID
	if err := writeMetadata(filepath.Join(runDir, "run.json"), meta); err != nil {
		return err
	}
	return nil
}

func allocateInvocation(runDir string) (string, error) {
	base := artifactNow().UTC().Format("20060102T150405.000000000Z")
	parent := filepath.Join(runDir, "invocations")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	for collision := 0; ; collision++ {
		name := base
		if collision > 0 {
			name = fmt.Sprintf("%s--%03d", base, collision)
		}
		dir := filepath.Join(parent, name)
		if err := os.Mkdir(dir, 0700); err == nil {
			return dir, nil
		} else if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
}
