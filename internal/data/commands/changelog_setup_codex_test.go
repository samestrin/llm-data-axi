package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 25 T2: the four-quote scanner fix must remain discoverable in a
// released Fixed section after later releases add their own notes.
func TestChangelogFixedNamesSetupFourQuoteCloser(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	const want = "- **`setup` no longer refuses a Codex config whose multi-line string ends in a four-quote closer.**"
	inFixed := false
	for _, line := range strings.Split(string(data), "\n") {
		if line == "### Fixed" {
			inFixed = true
			continue
		}
		if inFixed && strings.HasPrefix(line, "### ") {
			inFixed = false
		}
		if inFixed && line == want {
			return
		}
	}
	t.Fatalf("CHANGELOG.md Fixed sections have no entry %q", want)
}
