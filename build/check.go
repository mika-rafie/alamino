package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// check verifies the release archives in dist. With no -target it expects
// every archive of the release and its checksums, which is what the last job
// of a release runs. With -target it verifies only the named archives, which
// is what each system does right after it packages its own.
func (b *builder) check(args []string) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(b.stderr)
	var named multiFlag
	flags.Var(&named, "target", "an archive to check, by target name or \"host\" (repeatable; default: all, with checksums)")
	if err := flags.Parse(args); err != nil {
		return err
	}

	chosen := targets
	if len(named) > 0 {
		chosen = nil
		for _, name := range named {
			var t target
			var err error
			if name == "host" {
				t, err = hostTarget(b.goos, b.goarch)
			} else {
				t, err = targetNamed(name)
			}
			if err != nil {
				return err
			}
			chosen = append(chosen, t)
		}
	}

	var problems []string
	for _, t := range chosen {
		name := t.archiveName(b.stamp.Version)
		files, err := readArchive(filepath.Join(b.dist, name), t.format)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		found := checkArchive(t, files, b.stamp, inspectProgram)
		for _, problem := range found {
			problems = append(problems, name+": "+problem)
		}
		if len(found) == 0 {
			fmt.Fprintf(b.stdout, "ok    %s\n", name)
		}
	}
	if len(named) == 0 {
		found := checkChecksums(b.dist, b.stamp.Version)
		problems = append(problems, found...)
		if len(found) == 0 {
			fmt.Fprintf(b.stdout, "ok    %s\n", checksumsName)
		}
	}

	if len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintln(b.stdout, "FAIL  "+problem)
		}
		return fmt.Errorf("the release in %s is not complete", b.dist)
	}
	return nil
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// checkArchive compares what an archive holds with what its target says it
// must hold, and returns every difference.
func checkArchive(t target, files map[string]archived, s stamp, inspect func([]byte) (program, error)) []string {
	var problems []string
	expected := map[string]entry{}
	for _, e := range t.entries {
		expected[t.folder+"/"+e.path] = e
	}

	for name := range files {
		if _, wanted := expected[name]; !wanted {
			problems = append(problems, fmt.Sprintf("holds %s, which is not part of the release", name))
		}
	}
	for name, e := range expected {
		file, present := files[name]
		if !present {
			problems = append(problems, "lacks "+name)
			continue
		}
		if len(file.data) == 0 {
			problems = append(problems, name+" is empty")
			continue
		}
		switch e.kind {
		case plainFile:
		case bundleInfo:
			if want := "<string>" + s.Numeric() + "</string>"; !bytes.Contains(file.data, []byte(want)) {
				problems = append(problems, fmt.Sprintf("%s does not carry the version %s", name, s.Numeric()))
			}
		case cliProgram, appProgram:
			problems = append(problems, checkProgram(t, name, e.kind, file, inspect)...)
		}
	}
	sort.Strings(problems)
	return problems
}

func checkProgram(t target, name string, kind entryKind, file archived, inspect func([]byte) (program, error)) []string {
	found, err := inspect(file.data)
	if err != nil {
		return []string{fmt.Sprintf("%s is %v", name, err)}
	}
	var problems []string
	if found.goos != t.goos {
		problems = append(problems, fmt.Sprintf("%s is a %s program, want %s", name, found.goos, t.goos))
	}
	wantArches := append([]string(nil), t.arches...)
	sort.Strings(wantArches)
	if strings.Join(found.arches, "+") != strings.Join(wantArches, "+") {
		problems = append(problems, fmt.Sprintf("%s is built for %s, want %s", name, strings.Join(found.arches, "+"), strings.Join(wantArches, "+")))
	}
	if t.goos == "windows" {
		// The command-line program must print to the console it is run from,
		// and the app must not open one.
		if wantConsole := kind == cliProgram; found.console != wantConsole {
			problems = append(problems, fmt.Sprintf("%s opens a console: %t, want %t", name, found.console, wantConsole))
		}
	} else if file.mode&0o111 == 0 {
		problems = append(problems, name+" is not marked as a program that can be run")
	}
	return problems
}

const checksumsName = "checksums.txt"

// checksums writes the SHA-256 of every archive of the release in dist.
func (b *builder) checksums() error {
	var lines strings.Builder
	for _, t := range targets {
		name := t.archiveName(b.stamp.Version)
		sum, err := sha256File(filepath.Join(b.dist, name))
		if err != nil {
			return err
		}
		fmt.Fprintf(&lines, "%s  %s\n", sum, name)
	}
	out := filepath.Join(b.dist, checksumsName)
	fmt.Fprintln(b.stdout, "wrote "+out)
	return os.WriteFile(out, []byte(lines.String()), 0o644)
}

// checkChecksums verifies that checksums.txt lists exactly the archives of the
// release, each with the sum of the file that is there.
func checkChecksums(dist, version string) []string {
	data, err := os.ReadFile(filepath.Join(dist, checksumsName))
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", checksumsName, err)}
	}
	listed := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			return []string{fmt.Sprintf("%s: the line %q is not a sum and a name", checksumsName, scanner.Text())}
		}
		listed[fields[1]] = fields[0]
	}

	var problems []string
	wanted := map[string]bool{}
	for _, t := range targets {
		name := t.archiveName(version)
		wanted[name] = true
		sum, isListed := listed[name]
		if !isListed {
			problems = append(problems, fmt.Sprintf("%s: does not list %s", checksumsName, name))
			continue
		}
		actual, err := sha256File(filepath.Join(dist, name))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", checksumsName, err))
			continue
		}
		if actual != sum {
			problems = append(problems, fmt.Sprintf("%s: the sum of %s does not match the file", checksumsName, name))
		}
	}
	for name := range listed {
		if !wanted[name] {
			problems = append(problems, fmt.Sprintf("%s: lists %s, which is not part of the release", checksumsName, name))
		}
	}
	sort.Strings(problems)
	return problems
}

func sha256File(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
