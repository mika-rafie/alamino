//go:build !linux

package shellenv

import "errors"

// ErrOutOfMemory is the Linux OOM attribution sentinel. Other platforms never
// return it.
var ErrOutOfMemory = errors.New("ran out of memory")

// OwnOOMScoreScript returns script unchanged outside Linux.
func OwnOOMScoreScript(script string) string { return script }

// RaiseOOMScore does nothing outside Linux.
func RaiseOOMScore(int) {}

// OOMKillBaseline reports no counter outside Linux.
func OOMKillBaseline() (uint64, bool) { return 0, false }

// AttributeOOMKill returns err unchanged outside Linux.
func AttributeOOMKill(_ uint64, _ bool, err error) error { return err }
