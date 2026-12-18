package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The rules every workflow keeps: an action can only be the commit it was
// read at, a job holds only the permissions it names, and nothing a stranger
// can write (a branch name, a pull request title) is pasted into a script.

func workflowFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{
		filepath.Join("..", ".github", "workflows", "*.yml"),
		filepath.Join("..", ".github", "workflows", "*.yaml"),
	} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	if len(files) == 0 {
		t.Fatal("no workflow was found")
	}
	return files
}

func actionFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{
		filepath.Join("..", ".github", "actions", "*", "action.yml"),
		filepath.Join("..", ".github", "actions", "*", "action.yaml"),
	} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	return files
}

type workflowStep struct {
	Uses string         `yaml:"uses"`
	Run  string         `yaml:"run"`
	With map[string]any `yaml:"with"`
}

type workflowJob struct {
	Permissions    *map[string]string `yaml:"permissions"`
	TimeoutMinutes int                `yaml:"timeout-minutes"`
	Steps          []workflowStep     `yaml:"steps"`
}

type workflow struct {
	On          map[string]any         `yaml:"on"`
	Permissions *map[string]string     `yaml:"permissions"`
	Jobs        map[string]workflowJob `yaml:"jobs"`
}

type compositeAction struct {
	Runs struct {
		Steps []workflowStep `yaml:"steps"`
	} `yaml:"runs"`
}

func readYAML(t *testing.T, file string, into any) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

var (
	pinnedAction = regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40}$`)
	expression   = regexp.MustCompile(`\$\{\{\s*([^}]*?)\s*\}\}`)
)

func checkSteps(t *testing.T, where string, steps []workflowStep) {
	t.Helper()
	for _, step := range steps {
		if step.Uses != "" && !strings.HasPrefix(step.Uses, "./") && !pinnedAction.MatchString(step.Uses) {
			t.Errorf("%s uses %s, which is not pinned to a full commit", where, step.Uses)
		}
		if strings.HasPrefix(step.Uses, "actions/checkout@") && step.With["persist-credentials"] != false {
			t.Errorf("%s checks out the repository and leaves the token in its git folder: set persist-credentials to false", where)
		}
		for _, found := range expression.FindAllStringSubmatch(step.Run, -1) {
			// A value of the matrix is written in the workflow itself. Anything
			// else reaches a script through env, where it is data.
			if !strings.HasPrefix(found[1], "matrix.") {
				t.Errorf("%s pastes ${{ %s }} into a script: pass it through env", where, found[1])
			}
		}
	}
}

func TestWorkflowsKeepTheRules(t *testing.T) {
	for _, file := range workflowFiles(t) {
		name := filepath.Base(file)
		var parsed workflow
		readYAML(t, file, &parsed)

		if _, risky := parsed.On["pull_request_target"]; risky {
			t.Errorf("%s runs on pull_request_target, which gives a stranger's pull request the repository's token", name)
		}
		if parsed.Permissions == nil || len(*parsed.Permissions) != 0 {
			t.Errorf("%s must start from no permission at all (permissions: {}), and let each job name its own", name)
		}
		if len(parsed.Jobs) == 0 {
			t.Errorf("%s has no job", name)
		}
		for id, job := range parsed.Jobs {
			where := name + " job " + id
			if job.Permissions == nil {
				t.Errorf("%s names no permissions", where)
			}
			if job.TimeoutMinutes == 0 {
				t.Errorf("%s has no timeout-minutes, so a hung runner would hold it for six hours", where)
			}
			checkSteps(t, where, job.Steps)
		}
	}
}

func TestLocalActionsKeepTheRules(t *testing.T) {
	for _, file := range actionFiles(t) {
		var parsed compositeAction
		readYAML(t, file, &parsed)
		checkSteps(t, filepath.Base(filepath.Dir(file))+" action", parsed.Runs.Steps)
	}
}
