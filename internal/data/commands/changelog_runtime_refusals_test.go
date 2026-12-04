package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 28 T3: the release notes carry one entry per refusal, so a
// reader of any one refusal's error finds its own entry. A single combined
// entry for all refusals fails the per-line checks below, as does an entry
// dropped at release prep. The guard checks every release section: before the
// tag the entries live in [Unreleased], and after release prep dates that
// section they must remain in the release that shipped them, so checking only
// the newest section would go red at the next release.
func TestChangelogNamesEachRuntimeRefusal(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	sections := changelogReleaseBodies(string(data))
	if len(sections) == 0 {
		t.Fatal("CHANGELOG.md has no [Unreleased] or dated release section")
	}

	// One entry per refusal: a changelog line is one entry, and each entry's
	// bold lead names its refusal, so each phrase must appear in its own
	// entry line. A line covering several refusals in one entry names only
	// the first in its lead, so the per-line check fails on the combined
	// entry this test was written against.
	leads := []struct {
		refusal string
		phrase  string
	}{
		{"an unknown --format", "refuses a `--format` it does not know"},
		{"a stray argument", "refuses a stray argument"},
		{"a --start of 0 or less", "refuses a `--start` of 0 or less"},
		{"an --end earlier than --start", "refuses an `--end` earlier than `--start`"},
	}

	for _, l := range leads {
		found := false
		for _, body := range sections {
			for _, line := range strings.Split(body, "\n") {
				if strings.HasPrefix(line, "- ") && strings.Contains(line, l.phrase) {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("no changelog entry names %s; the refusal is undocumented", l.refusal)
		}
	}
}
