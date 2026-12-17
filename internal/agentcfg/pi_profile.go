package agentcfg

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
)

// PiProfile pins Pi to one exact provider/model and effort, not a credential
// or a routing policy. A request may omit one field; a stored profile must
// have both resolved.
type PiProfile struct {
	Model  string `json:"model"`
	Effort Effort `json:"effort"`
}

// ValidateRequest accepts only identifier-shaped, provider-qualified models.
// In particular, URLs, glob patterns and Pi's :thinking shorthand are not pins.
// Do not quote invalid input in errors: it may be an accidentally pasted
// credential.
func (p *PiProfile) ValidateRequest() error {
	if p == nil {
		return nil
	}
	if p.Model == "" && p.Effort == "" {
		return fmt.Errorf("Pi profile requires model or effort")
	}
	if p.Model != "" {
		parts := strings.Split(p.Model, "/")
		if len(parts) < 2 || len(p.Model) > 256 {
			return fmt.Errorf("Pi model must be an exact provider/model ID")
		}
		for _, part := range parts {
			if part == "" || part == "." || part == ".." || part[0] == '-' {
				return fmt.Errorf("Pi model must be an exact provider/model ID")
			}
			for _, c := range part {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-", c)) {
					return fmt.Errorf("Pi model must be an exact provider/model ID (no URL, pattern, or thinking suffix)")
				}
			}
		}
	}
	if p.Effort != "" {
		effort, err := ParseEffort(string(p.Effort))
		if err != nil || effort != p.Effort {
			return fmt.Errorf("invalid Pi effort (valid: %s)", strings.Join(EffortNames(), ", "))
		}
	}
	return nil
}

// Validate is ValidateRequest plus the stored-profile rule that both knobs
// are set.
func (p *PiProfile) Validate() error {
	if p == nil {
		return nil
	}
	if err := p.ValidateRequest(); err != nil {
		return err
	}
	if p.Model == "" || p.Effort == "" {
		return fmt.Errorf("Pi profile requires both model and effort")
	}
	return nil
}

// Matches reports whether request is compatible with the resolved profile p.
// A request may omit a knob, never replace one: only its explicit knobs are
// compared.
func (p *PiProfile) Matches(request *PiProfile) bool {
	return request == nil || p != nil && (request.Model == "" || request.Model == p.Model) && (request.Effort == "" || request.Effort == p.Effort)
}

// Value stores a valid profile as JSON text (database/sql/driver.Valuer).
func (p PiProfile) Value() (driver.Value, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(p)
	return string(b), err
}

// Scan reads the JSON text Value wrote and validates it (database/sql.Scanner).
func (p *PiProfile) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		return fmt.Errorf("invalid persisted Pi profile")
	}
	if err := json.Unmarshal(b, p); err != nil {
		return fmt.Errorf("invalid persisted Pi profile")
	}
	return p.Validate()
}

// PinnedBaseArgs removes live native selectors and binds the provider explicitly.
// Pi's inferred provider/model path can otherwise fall back across providers
// when authentication changes. Model/effort still go through NativeArgs.
func (p *PiProfile) PinnedBaseArgs(raw []string) []string {
	args, _ := PiSelectionArgs(raw)
	provider, _, _ := strings.Cut(p.Model, "/")
	return append(args, "--provider", provider)
}

// PiSelectionArgs strips only Pi's native selection flags, and reports
// whether any was present. With them removed, raw extra arguments can no
// longer pin a knob, so NativeArgs emits the profile's values.
func PiSelectionArgs(args []string) (remaining []string, found bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		flag, _, inline := strings.Cut(arg, "=")
		switch flag {
		case "--model", "--provider", "--thinking", "--models":
			found = true
			if !inline && i+1 < len(args) {
				i++
			}
		default:
			remaining = append(remaining, arg)
		}
	}
	return remaining, found
}
