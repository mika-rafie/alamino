//go:build !windowcheck_open

package desktop

// PolicyEnforced tells whether this program serves the window with its policy.
// It is true in every program that is shipped, and in every program a person
// runs.
const PolicyEnforced = true
