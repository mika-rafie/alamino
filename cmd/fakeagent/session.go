package main

import (
	"crypto/rand"
	"encoding/hex"
)

// newSessionID returns a session identity no other invocation has, so a test
// can tell a resumed session from a new one.
func newSessionID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}
