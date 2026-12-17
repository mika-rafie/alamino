package agentsession

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	globalConfigDir, err := os.MkdirTemp("", "alamino-agentsession-tests-")
	if err != nil {
		panic(err)
	}
	os.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(globalConfigDir, "gitconfig"))
	// Git reads these from the environment ahead of any config file. A test
	// run started from a git hook, from `git rebase --exec`, or by a tool that
	// injects config inherits them, so they are cleared for the whole test
	// process. A test that needs one sets it with t.Setenv.
	for _, key := range []string{
		"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS",
		"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_AUTHOR_DATE",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_COMMITTER_DATE",
	} {
		os.Unsetenv(key)
	}
	code := m.Run()
	os.RemoveAll(globalConfigDir)
	os.Exit(code)
}
