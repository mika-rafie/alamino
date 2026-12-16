//go:build windowcheck_open

package desktop

// PolicyEnforced is false in one program only: the second build of the window
// check, which serves the interface without its policy to show that each check
// resting on the policy then fails. The app refuses to compile with this tag
// (cmd/alamino-app/policy_open.go).
const PolicyEnforced = false
