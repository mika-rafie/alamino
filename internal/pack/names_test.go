package pack_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The roles of swarm-forge's packs. No program names one: a role comes
// from the pack it is in, so a pack with other roles needs no other code.
var realRole = regexp.MustCompile(`(?i)\b(coder|cleaner|specifier|refactorer|architect|hardender)\b`)

func TestNoProgramNamesARoleOfAPack(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, dir := range []string{"internal", "cmd", filepath.Join("frontend", "src")} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			name := d.Name()
			switch {
			case strings.HasSuffix(name, "_test.go"), strings.Contains(name, ".test."):
				return nil
			case !strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".tsx"):
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(data), "\n") {
				if m := realRole.FindString(line); m != "" {
					t.Errorf("%s:%d names the role %q of a pack", path, i+1, m)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
