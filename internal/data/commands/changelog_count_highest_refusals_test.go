package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 27 T4: the release notes must tell a reader that count and
// highest refuse an argument or flag they would ignore, and that the MCP
// count tool sends pattern only in files mode. An MCP client that sent a
// pattern with a non-files mode would otherwise meet the CLI's new refusal as
// an error with no note saying the server now drops it there (mcpserver
// buildCountArgs), and a caller who upgraded after the CLI started refusing a
// stray word needs the entry naming the refusal to find what changed.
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
			// The MCP entry names the tool and the files-mode-only forwarding.
			if strings.Contains(line, "MCP") && strings.Contains(line, "`count`") && strings.Contains(line, "`pattern`") && strings.Contains(line, "files mode") {
				mcp = true
			}
		}
	}

	if !cli {
		t.Error("no changelog entry says count and highest refuse with a usage error (exit 2); the CLI refusal is undocumented")
	}
	if !mcp {
		t.Error("no changelog entry says the MCP count tool sends pattern only in files mode; the MCP handler change is undocumented")
	}
}

// changelogReleaseBodies returns the body of the [Unreleased] section plus the
// body of every dated release section, each up to the next "## " heading. The
// guard checks all of them: before the tag the entry lives in [Unreleased],
// and after release prep dates that section it must remain in the release that
// shipped it, so checking only the newest section would go red at the next
// release.
func changelogReleaseBodies(changelog string) []string {
	lines := strings.Split(changelog, "\n")
	var bodies []string
	for i, line := range lines {
		if !strings.HasPrefix(line, "## [") {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(lines[end], "## ") {
			end++
		}
		bodies = append(bodies, strings.Join(lines[i+1:end], "\n"))
	}
	return bodies
}
