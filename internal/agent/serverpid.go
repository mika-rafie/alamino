package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ServerPIDInfo records a managed server's identity on disk so that a
// later process can stop the servers a crashed predecessor left behind. The
// file is written after the subprocess starts and deleted after it shuts down
// cleanly. Owner is the label its starter passed to SetServerPIDsDir;
// OwnerPID and OwnerStartedAt identify that starter process.
type ServerPIDInfo struct {
	PID            int       `json:"pid"`
	Owner          string    `json:"owner,omitempty"`
	OwnerPID       int       `json:"owner_pid,omitempty"`
	OwnerStartedAt time.Time `json:"owner_started_at,omitempty"`
	Agent          string    `json:"agent"`
	Bin            string    `json:"bin"`
	Port           int       `json:"port"`
	StartedAt      time.Time `json:"started_at"`
}

var (
	serverPIDsDirMu  sync.RWMutex
	serverPIDsDir    string
	serverPIDOwner   string
	processStartedAt = time.Now().UTC()

	renameServerPIDFile       = os.Rename
	sleepServerPIDRenameRetry = func() { time.Sleep(2 * time.Millisecond) }
	isTransientPIDRenameError = isTransientPIDReplaceError
)

// SetServerPIDsDir configures where managed-server PID files are written and
// the owner label recorded in each one. A program that starts agents points
// this at paths.ServerPIDsDir() at startup and names itself as owner. An
// empty dir disables PID tracking, which is the default.
func SetServerPIDsDir(dir, owner string) {
	serverPIDsDirMu.Lock()
	defer serverPIDsDirMu.Unlock()
	serverPIDsDir = dir
	serverPIDOwner = owner
}

func currentServerPIDsDir() string {
	serverPIDsDirMu.RLock()
	defer serverPIDsDirMu.RUnlock()
	return serverPIDsDir
}

func currentServerPIDOwner() string {
	serverPIDsDirMu.RLock()
	defer serverPIDsDirMu.RUnlock()
	return serverPIDOwner
}

// CurrentServerPIDsDir returns the configured directory for PID tracking
// files, or "" if tracking is disabled.
func CurrentServerPIDsDir() string { return currentServerPIDsDir() }

// CurrentServerPIDOwner returns the owner label recorded in new PID files.
func CurrentServerPIDOwner() string { return currentServerPIDOwner() }

// CurrentProcessStartedAt returns the time this process recorded at startup,
// which new PID files carry as OwnerStartedAt.
func CurrentProcessStartedAt() time.Time { return processStartedAt }

// writeServerPIDFile serializes info into a uniquely named file under dir
// and returns the file path. When dir is empty the call is a no-op and the
// empty string is returned so callers can treat "no tracking" uniformly.
// Failures are logged but not surfaced because PID tracking is best-effort
// and shouldn't block a server from starting.
func writeServerPIDFile(dir string, info ServerPIDInfo) string {
	if dir == "" {
		return ""
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logs().Warn("create server pid dir", "dir", dir, "error", err)
		return ""
	}
	name := fmt.Sprintf("%s-%d.json", info.Agent, info.PID)
	path := filepath.Join(dir, name)
	data, err := json.Marshal(info)
	if err != nil {
		logs().Warn("marshal server pid", "error", err)
		return ""
	}
	tmp, err := os.CreateTemp(dir, name+".tmp-*")
	if err != nil {
		logs().Warn("create server pid temp file", "dir", dir, "error", err)
		return ""
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		logs().Warn("write server pid temp file", "path", tmpPath, "error", err)
		return ""
	}
	if err := tmp.Close(); err != nil {
		logs().Warn("close server pid temp file", "path", tmpPath, "error", err)
		return ""
	}
	if err := replaceServerPIDFile(tmpPath, path); err != nil {
		logs().Warn("write server pid file", "path", path, "error", err)
		return ""
	}
	tmpPath = ""
	return path
}

func replaceServerPIDFile(tmpPath, path string) error {
	const maxAttempts = 50

	for attempt := 0; ; attempt++ {
		err := renameServerPIDFile(tmpPath, path)
		if err == nil {
			return nil
		}
		if attempt >= maxAttempts-1 || !isTransientPIDRenameError(err) {
			return err
		}
		sleepServerPIDRenameRetry()
	}
}

// removeServerPIDFile deletes path, silently ignoring missing files.
func removeServerPIDFile(path string) {
	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		logs().Warn("remove server pid file", "path", path, "error", err)
	}
}
