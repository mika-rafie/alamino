package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

// devProfile is the AppArmor profile for the programs built in this checkout.
//
// Ubuntu 23.10 and later let a program set up a user namespace only when a
// profile allows it, and WebKit's sandbox needs one. The archive carries a
// profile for the app where the README installs it. This one is for a
// developer and for CI: it names the programs the build writes into bin/ and
// the app the try step unpacks, each by its full path, and nothing else.
func (b *builder) devProfile() (string, error) {
	// AppArmor matches a program by the path it really has.
	root, err := filepath.EvalSymlinks(b.root)
	if err != nil {
		return "", err
	}
	return devProfileFor(filepath.ToSlash(root))
}

func devProfileFor(root string) (string, error) {
	// The path is written into the profile as the start of a pattern.
	if strings.ContainsAny(root, "*?[]{}^\"\\ \t\n") {
		return "", fmt.Errorf("the checkout's path %q holds a space or a character AppArmor reads as part of a pattern", root)
	}
	programs := []string{
		"bin/alamino-app",
		"bin/" + windowCheckName,
		"bin/" + openWindowCheckName,
		tryFolder + "/" + tryFolderPrefix + "*/" + tryUnpacked + "/alamino/alamino-app",
	}
	return fmt.Sprintf(`# AppArmor profile for the programs built in one checkout of alamino.
# Written by: go run ./build apparmor
#
# Load it with apparmor_parser -r. It lasts until the next restart.

abi <abi/4.0>,
include <tunables/global>

profile alamino-dev %s/{%s} flags=(unconfined) {
  userns,
}
`, root, strings.Join(programs, ",")), nil
}

func (b *builder) printDevProfile() error {
	profile, err := b.devProfile()
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(b.stdout, profile)
	return err
}
