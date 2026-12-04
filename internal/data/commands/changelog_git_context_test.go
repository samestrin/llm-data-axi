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
func TestChangelogLatestReleaseNamesGitContextEmptyLists(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	release, ok := latestReleaseSection(string(data))
	if !ok {
		t.Fatal("CHANGELOG.md has no dated release section")
	}

	// Any other unreleased entry may name git-context for a different change, so
	// one entry naming the command but not both keys is not a failure by itself.
	// The test fails only when no entry says all three.
	var namedCommand []string
	for _, line := range strings.Split(release, "\n") {
		if !strings.HasPrefix(line, "- ") || !strings.Contains(line, "`git-context`") {
			continue
		}
		if strings.Contains(line, "`commits`") && strings.Contains(line, "`remotes`") {
			return
		}
		namedCommand = append(namedCommand, line)
	}

	if len(namedCommand) > 0 {
		t.Fatalf("no latest-release `git-context` entry names both `commits` and `remotes`; entries naming the command:\n%s",
			strings.Join(namedCommand, "\n"))
	}
	t.Fatal("no latest-release entry names `git-context`, so the empty-list fix is undocumented")
}

// latestReleaseSection returns the body of the newest dated release heading:
// the first section from changelogSections that is not [Unreleased]. It fails
// closed when there is no dated release. This keeps the documentation guard
// live after release prep renames [Unreleased].
func latestReleaseSection(changelog string) (string, bool) {
	for _, s := range changelogSections(changelog) {
		if !strings.HasPrefix(s.heading, "## [Unreleased]") {
			return s.body, true
		}
	}
	return "", false
}
