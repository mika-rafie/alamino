package quality

import (
	"bufio"
	"bytes"
	"path"
	"strconv"
	"strings"
)

// Count is how much of a file the tests ran: its statements for Go, its
// lines for the languages whose report is LCOV.
type Count struct {
	Covered int `json:"covered"`
	Total   int `json:"total"`
}

// Add adds another count to this one.
func (c Count) Add(other Count) Count {
	return Count{Covered: c.Covered + other.Covered, Total: c.Total + other.Total}
}

// GoProfile reads a Go cover profile of one module: module is the module's
// path, and folder is where the module is, from the top of the repository.
// It returns the count of each file of the module it names, by its path from
// the top of the repository. A block named twice, as `go test ./...` can,
// counts once, and as run when any of its counts is not zero.
func GoProfile(text []byte, module, folder string) map[string]Count {
	type block struct {
		statements int
		ran        bool
	}
	blocks := map[string]map[string]*block{}
	scanner := bufio.NewScanner(bytes.NewReader(text))
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "mode:") || line == "" {
			continue
		}
		// name.go:12.34,15.2 3 1
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		colon := strings.LastIndex(fields[0], ":")
		if colon < 0 {
			continue
		}
		name, where := fields[0][:colon], fields[0][colon+1:]
		statements, err1 := strconv.Atoi(fields[1])
		count, err2 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil {
			continue
		}
		rest, ok := strings.CutPrefix(name, module+"/")
		if !ok {
			continue
		}
		file := path.Join(folder, rest)
		if blocks[file] == nil {
			blocks[file] = map[string]*block{}
		}
		b := blocks[file][where]
		if b == nil {
			b = &block{statements: statements}
			blocks[file][where] = b
		}
		b.ran = b.ran || count > 0
	}
	counts := map[string]Count{}
	for file, of := range blocks {
		var c Count
		for _, b := range of {
			c.Total += b.statements
			if b.ran {
				c.Covered += b.statements
			}
		}
		counts[file] = c
	}
	return counts
}

// LCOV reads an LCOV report. find turns the name a record gives its file
// into the path of that file from the top of the repository, and says
// whether it is one; a record of another file is passed over. A line named
// twice counts once, and as run when any of its counts is not zero.
func LCOV(text []byte, find func(name string) (string, bool)) map[string]Count {
	lines := map[string]map[int]bool{}
	var current map[int]bool
	scanner := bufio.NewScanner(bytes.NewReader(text))
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "SF:"):
			current = nil
			if file, ok := find(strings.TrimPrefix(line, "SF:")); ok {
				if lines[file] == nil {
					lines[file] = map[int]bool{}
				}
				current = lines[file]
			}
		case strings.HasPrefix(line, "DA:") && current != nil:
			number, hits, ok := strings.Cut(strings.TrimPrefix(line, "DA:"), ",")
			if !ok {
				continue
			}
			hits, _, _ = strings.Cut(hits, ",")
			n, err1 := strconv.Atoi(number)
			h, err2 := strconv.ParseInt(hits, 10, 64)
			if err1 != nil || err2 != nil {
				continue
			}
			current[n] = current[n] || h > 0
		case line == "end_of_record":
			current = nil
		}
	}
	counts := map[string]Count{}
	for file, of := range lines {
		var c Count
		for _, ran := range of {
			c.Total++
			if ran {
				c.Covered++
			}
		}
		counts[file] = c
	}
	return counts
}
