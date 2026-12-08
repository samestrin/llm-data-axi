package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 33 T6: the CHANGELOG must record that setup gained
// --uninstall, and the entry must carry the "(epic 33)" marker so a reader
// can trace it to the work that shipped it. A release note that drops the
// feature or its marker hides what changed between releases; the entry is
// found by its bold lead, so an entry that loses the marker or is renamed
// turns the guard red instead of being skipped.
func TestChangelogSetupUninstallEntryCarriesMarker(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	const lead = "- **`setup` gains `--uninstall`, which removes exactly what `setup` wrote.**"
	found := false
	for _, body := range changelogReleaseBodies(string(data)) {
		for _, line := range strings.Split(body, "\n") {
			if !strings.HasPrefix(line, lead) {
				continue
			}
			found = true
			if !strings.HasSuffix(strings.TrimRight(line, " "), "(epic 33)") {
				t.Errorf("changelog entry %q does not end with (epic 33)", lead)
			}
			// The entry must state the failure contract too: a caller
			// reading the notes needs to know what an apply failure
			// reports, not just that the flag exists.
			for _, want := range []string{"`removed`", "`failed`", "`not_attempted`", "`--dry-run`"} {
				if !strings.Contains(line, want) {
					t.Errorf("changelog entry %q does not mention %s", lead, want)
				}
			}
		}
	}
	if !found {
		t.Errorf("no changelog entry begins %q; setup --uninstall is undocumented", lead)
	}
}
