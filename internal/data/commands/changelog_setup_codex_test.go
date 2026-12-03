package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 25 T2: the four-quote scanner fix must be discoverable in the
// latest release's Fixed notes, which contain the T1 implementation.
func TestChangelogLatestReleaseFixedNamesSetupFourQuoteCloser(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	release, ok := latestReleaseSection(string(data))
	if !ok {
		t.Fatal("CHANGELOG.md has no dated release section")
	}

	const want = "- **`setup` no longer refuses a Codex config whose multi-line string ends in a four-quote closer.**"
	inFixed := false
	for _, line := range strings.Split(release, "\n") {
		if line == "### Fixed" {
			inFixed = true
			continue
		}
		if inFixed && strings.HasPrefix(line, "### ") {
			break
		}
		if inFixed && line == want {
			return
		}
	}
	t.Fatalf("CHANGELOG.md latest release Fixed section has no entry %q", want)
}
