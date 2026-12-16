package runenv

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TranscriptHomes pins the directories agent session files are discovered
// under, independently of agent authentication. Both roots are resolved by
// the caller, including defaults, so the environment of whichever process
// later reads the sessions cannot select a different account. A nil
// *TranscriptHomes pins nothing.
type TranscriptHomes struct {
	ClaudeConfigDir string `json:"claude_config_dir"`
	CodexHome       string `json:"codex_home"`
}

// CaptureTranscriptHomes resolves both roots from this process's environment
// (CLAUDE_CONFIG_DIR, CODEX_HOME), falling back to ~/.claude and ~/.codex.
func CaptureTranscriptHomes() *TranscriptHomes {
	home, _ := os.UserHomeDir()
	claude := os.Getenv("CLAUDE_CONFIG_DIR")
	if claude == "" && home != "" {
		claude = filepath.Join(home, ".claude")
	}
	codex := os.Getenv("CODEX_HOME")
	if codex == "" && home != "" {
		codex = filepath.Join(home, ".codex")
	}
	return &TranscriptHomes{ClaudeConfigDir: claude, CodexHome: codex}
}

// ValidateClaude reports whether the Claude root is an absolute path. A nil
// receiver is valid.
func (h *TranscriptHomes) ValidateClaude() error {
	if h == nil {
		return nil
	}
	return validateTranscriptHome("CLAUDE_CONFIG_DIR", h.ClaudeConfigDir)
}

// ValidateCodex reports whether the Codex root is an absolute path. A nil
// receiver is valid.
func (h *TranscriptHomes) ValidateCodex() error {
	if h == nil {
		return nil
	}
	return validateTranscriptHome("CODEX_HOME", h.CodexHome)
}

func validateTranscriptHome(name, path string) error {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return fmt.Errorf("%s transcript home must be an absolute path", name)
	}
	return nil
}

// Value stores the roots as JSON text (database/sql/driver.Valuer).
func (h TranscriptHomes) Value() (driver.Value, error) {
	b, err := json.Marshal(h)
	return string(b), err
}

// Scan reads the JSON text Value wrote (database/sql.Scanner).
func (h *TranscriptHomes) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		return fmt.Errorf("invalid persisted transcript homes")
	}
	if err := json.Unmarshal(b, h); err != nil {
		return fmt.Errorf("invalid persisted transcript homes")
	}
	return nil
}
