package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 27 T4: the release notes must tell a reader that count and
// highest refuse an argument or flag they would ignore, and that the MCP
// count tool forwards pattern on every call, so a pattern sent outside
// files mode is the CLI's usage error instead of a silently ignored input.
// A caller who upgraded after the CLI started refusing a stray word needs
// the entry naming the refusal to find what changed.
func TestChangelogNamesCountAndHighestRefusals(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	sections := changelogReleaseBodies(string(data))
	if len(sections) == 0 {
		t.Fatal("CHANGELOG.md has no [Unreleased] or dated release section")
	}

	cli, mcp := false, false
	for _, body := range sections {
		for _, line := range strings.Split(body, "\n") {
			if !strings.HasPrefix(line, "- ") {
				continue
			}
			// The CLI entry names both commands and the usage error they
			// now return. It keys on those tokens, not on prose such as
			// "stray", so rewording the entry does not turn the guard red.
			if strings.Contains(line, "`highest`") && strings.Contains(line, "`count`") && strings.Contains(line, "exit 2") {
				cli = true
			}
			// The MCP entry names the tool and the forwarding, so a dropped
			// pattern can never read as documented behavior again.
			if strings.Contains(line, "MCP") && strings.Contains(line, "`count`") && strings.Contains(line, "`pattern`") && strings.Contains(line, "files mode") {
				mcp = true
			}
		}
	}

	if !cli {
		t.Error("no changelog entry says count and highest refuse with a usage error (exit 2); the CLI refusal is undocumented")
	}
	if !mcp {
		t.Error("no changelog entry says the MCP count tool forwards pattern and errors outside files mode; the MCP handler change is undocumented")
	}
}

// Defends epic 30 T3: both epic 27 entries carry the "(epic 27)" marker, so a
// reader can trace each one to the work that shipped it. Each entry is found
// by its bold lead, so an entry that loses the marker or is renamed turns the
// guard red instead of being skipped.
func TestChangelogEpic27EntriesCarryMarker(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	leads := []string{
		"- **`count` and `highest` refuse an argument or flag they would ignore.**",
		"- **The MCP `count` tool forwards `pattern` on every call, and a pattern sent outside files mode is the CLI's usage error.**",
	}
	for _, lead := range leads {
		found := false
		for _, body := range changelogReleaseBodies(string(data)) {
			for _, line := range strings.Split(body, "\n") {
				if !strings.HasPrefix(line, lead) {
					continue
				}
				found = true
				if !strings.HasSuffix(strings.TrimRight(line, " "), "(epic 27)") {
					t.Errorf("changelog entry %q does not end with (epic 27)", lead)
				}
			}
		}
		if !found {
			t.Errorf("no changelog entry begins %q", lead)
		}
	}
}

// changelogSection is one "## [" release heading and its body, up to the next
// "## " heading.
type changelogSection struct {
	heading string
	body    string
}

// changelogSections is the one CHANGELOG section parser: it returns the
// [Unreleased] section and every dated release section, in file order. Both
// changelogReleaseBodies and latestReleaseSection read through it, so the
// guards cannot disagree on where a section starts or ends.
func changelogSections(changelog string) []changelogSection {
	lines := strings.Split(changelog, "\n")
	var sections []changelogSection
	for i, line := range lines {
		if !strings.HasPrefix(line, "## [") {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(lines[end], "## ") {
			end++
		}
		sections = append(sections, changelogSection{heading: line, body: strings.Join(lines[i+1:end], "\n")})
	}
	return sections
}

// changelogReleaseBodies returns the body of the [Unreleased] section plus the
// body of every dated release section. The guard checks all of them: before
// the tag the entry lives in [Unreleased], and after release prep dates that
// section it must remain in the release that shipped it, so checking only the
// newest section would go red at the next release.
func changelogReleaseBodies(changelog string) []string {
	var bodies []string
	for _, s := range changelogSections(changelog) {
		bodies = append(bodies, s.body)
	}
	return bodies
}

// Defends epic 30 T2: both CHANGELOG guards read sections through one parser,
// so the all-releases guards and the latest-release guards cannot drift on
// where a section starts or ends. The fixture pins what each wrapper takes
// from the shared parser: every section for changelogReleaseBodies, and the
// first dated one for latestReleaseSection.
func TestChangelogSectionsSharedParser(t *testing.T) {
	const changelog = "# Changelog\n\nintro\n\n## [Unreleased]\n\n- u\n\n## [2.0.0] - 2026-01-02\n\n- b\n\n## [1.0.0] - 2026-01-01\n\n- a\n"

	sections := changelogSections(changelog)
	wantHeadings := []string{"## [Unreleased]", "## [2.0.0] - 2026-01-02", "## [1.0.0] - 2026-01-01"}
	if len(sections) != len(wantHeadings) {
		t.Fatalf("changelogSections returned %d sections, want %d: %#v", len(sections), len(wantHeadings), sections)
	}
	for i, want := range wantHeadings {
		if sections[i].heading != want {
			t.Errorf("section %d heading = %q, want %q", i, sections[i].heading, want)
		}
	}

	bodies := changelogReleaseBodies(changelog)
	wantBodies := []string{"\n- u\n", "\n- b\n", "\n- a\n"}
	if len(bodies) != len(wantBodies) {
		t.Fatalf("changelogReleaseBodies returned %d bodies, want %d: %#v", len(bodies), len(wantBodies), bodies)
	}
	for i, want := range wantBodies {
		if bodies[i] != want {
			t.Errorf("body %d = %q, want %q", i, bodies[i], want)
		}
	}

	latest, ok := latestReleaseSection(changelog)
	if !ok || latest != "\n- b\n" {
		t.Errorf("latestReleaseSection = %q, %v; want the first dated body %q, true", latest, ok, "\n- b\n")
	}
	if _, ok := latestReleaseSection("# Changelog\n\n## [Unreleased]\n\n- u\n"); ok {
		t.Error("latestReleaseSection found a dated release in a changelog that has only [Unreleased]")
	}
}
