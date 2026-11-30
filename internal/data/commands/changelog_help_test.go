package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 22 T7: the changelog entry for next steps must name every
// command that gained a help[] list, or a reader of the release notes misses
// one and cannot tell which commands have the new field.
func TestChangelogNamesEveryCommandCarryingHelp(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRootDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}

	const prefix = "- **Seven more commands now carry a `help[]` list"
	var entry string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, prefix) {
			entry = line
			break
		}
	}
	if entry == "" {
		t.Fatalf("CHANGELOG.md has no line beginning %q", prefix)
	}

	for _, want := range []string{
		"`count`", "`highest`", "`multiexists`", "`tree`",
		"`stats`", "`discover-tests`", "`detect`",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("next-steps entry must name %s:\n%s", want, entry)
		}
	}
}
