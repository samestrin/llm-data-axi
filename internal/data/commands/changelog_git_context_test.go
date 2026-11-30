package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 24 T2: the release notes must tell a reader that git-context now
// prints `commits` and `remotes` as empty lists. A caller who upgraded to fix a
// dropped key has to be able to find the fix in the changelog, and the entry has
// to name the command and both keys, or the note cannot be matched to the
// behaviour change in git_context.go (which dropped omitempty on both fields).
func TestChangelogUnreleasedNamesGitContextEmptyLists(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	unreleased, ok := unreleasedSection(string(data))
	if !ok {
		t.Fatal("CHANGELOG.md has no `## [Unreleased]` section")
	}

	// Any other unreleased entry may name git-context for a different change, so
	// one entry naming the command but not both keys is not a failure by itself.
	// The test fails only when no entry says all three.
	var namedCommand []string
	for _, line := range strings.Split(unreleased, "\n") {
		if !strings.HasPrefix(line, "- ") || !strings.Contains(line, "`git-context`") {
			continue
		}
		if strings.Contains(line, "`commits`") && strings.Contains(line, "`remotes`") {
			return
		}
		namedCommand = append(namedCommand, line)
	}

	if len(namedCommand) > 0 {
		t.Fatalf("no Unreleased `git-context` entry names both `commits` and `remotes`; entries naming the command:\n%s",
			strings.Join(namedCommand, "\n"))
	}
	t.Fatal("no Unreleased entry names `git-context`, so the empty-list fix is undocumented")
}

// unreleasedSection returns the body of the `## [Unreleased]` heading, up to the
// next release heading. It fails closed: a changelog without that heading
// returns false rather than silently searching the whole file, so a released
// entry can never satisfy a test about the next release.
func unreleasedSection(changelog string) (string, bool) {
	lines := strings.Split(changelog, "\n")
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "## [Unreleased]") {
			start = i + 1
			continue
		}
		if start >= 0 && strings.HasPrefix(line, "## ") {
			return strings.Join(lines[start:i], "\n"), true
		}
	}
	if start < 0 {
		return "", false
	}
	return strings.Join(lines[start:], "\n"), true
}
