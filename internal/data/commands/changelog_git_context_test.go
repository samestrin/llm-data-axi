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

// latestReleaseSection returns the body of the newest dated release heading,
// up to the next heading. It fails closed when there is no dated release. This
// keeps the documentation guard live after release prep renames [Unreleased].
func latestReleaseSection(changelog string) (string, bool) {
	lines := strings.Split(changelog, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "## [") || strings.HasPrefix(line, "## [Unreleased]") {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(lines[end], "## ") {
			end++
		}
		return strings.Join(lines[i+1:end], "\n"), true
	}
	return "", false
}
