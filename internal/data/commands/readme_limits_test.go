package commands

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The README's ## Limits section and the catalog entry's exception are two
// lists of the same gaps. A reviewer at kunchenguid/axi reads the entry; a
// user reads the README. These tests defend against the two drifting apart:
// the README saying "selected search results" where the entry names the exact
// carriers, or dropping the session-start half of the lifecycle gap. Each
// phrase is checked against BOTH texts, so a reword on either side fails here
// instead of silently diverging.

// markdownSection returns the body of a level-2 heading, up to the next
// level-2 heading or end of file. ok is false when the heading is absent, so
// a renamed section fails the caller rather than matching against "".
func markdownSection(content, name string) (string, bool) {
	header := "## " + name
	lines := strings.Split(content, "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimRight(l, " \t") == header {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return "", false
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n"), true
}

// Defends the extractor both ways: a present section (including the last one
// in the file) is returned without its heading or the next section, and a
// missing or renamed section reports false instead of an empty match.
func TestMarkdownSection(t *testing.T) {
	doc := "# Title\n\n## Limits\n\n- gap one\n- gap two\n\n## Documentation\n\n- [entry](docs/axi-catalog-entry.yaml)\n"
	for _, c := range []struct {
		name string
		want string
		ok   bool
	}{
		{"Limits", "\n- gap one\n- gap two\n", true},
		{"Documentation", "\n- [entry](docs/axi-catalog-entry.yaml)\n", true},
		{"Known AXI gaps", "", false},
	} {
		got, ok := markdownSection(doc, c.name)
		if ok != c.ok || got != c.want {
			t.Errorf("markdownSection(%q) = %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func readmeFileSection(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRootDir, "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	section, ok := markdownSection(string(b), name)
	if !ok {
		t.Fatalf("README.md has no ## %s section", name)
	}
	return section
}

// Defends the task's done-when: the README's Limits and the entry's exception
// are word-for-word consistent in substance. Every phrase below must appear
// in both texts; the groups are the entry's two numbered remainders.
func TestReadmeLimitsMirrorTheCatalogException(t *testing.T) {
	e, _ := readCatalogEntry(t)
	exception := strings.ToLower(e.Admission.Exception)
	limits := strings.ToLower(readmeFileSection(t, "Limits"))

	gaps := map[string][]string{
		"session-end lifecycle-capture hook": {
			"session-end",
			"no session state",
			"no transcript",
			"record of files touched",
			"session-start",
			"claude code, codex and opencode",
		},
		"scoped help[] next steps": {
			"help[]",
			"scoped",
			"home view",
			"empty grep or multigrep",
			"truncated search line",
			"git-changes",
			"multiexists",
			"any missing path",
			"empty or cut result",
			"count",
			"highest",
			"tree",
			"stats",
			"discover-tests",
			"detect",
		},
	}
	for gap, phrases := range gaps {
		for _, p := range phrases {
			if !strings.Contains(exception, p) {
				t.Errorf("%s: exception no longer states %q (%s); update this guard with the entry", catalogEntryFile, p, gap)
			}
			if !strings.Contains(limits, p) {
				t.Errorf("README.md ## Limits does not state %q (%s); it must mirror the catalog exception", p, gap)
			}
		}
	}
}

// helpDriftRun is one empty-or-cut run of a command the README's Limits
// bullet names. wantCode is the exit the run must have (a missing path is an
// error, exit 1, and its help rides in the error document); chdir, when set,
// is the directory the run happens in (git-changes outside a repository).
type helpDriftRun struct {
	args     []string
	wantCode int
	chdir    string
}

// helpDriftFixtures builds one empty-or-cut fixture per command that carries
// help[] on a result. Every entry must stay a run the README bullet describes:
// the drift test below compares this table's keys with the names in the bullet
// and then runs each fixture, so removing a command's emptyHelp call fails
// there instead of leaving the README advertising help the CLI no longer gives.
func helpDriftFixtures(t *testing.T) map[string][]helpDriftRun {
	t.Helper()

	searchDir := grepFixture(t)

	cutDir := t.TempDir()
	// --max-size counts whole MB (minimum 1), so the cut fixture needs a file
	// over 1MB; the same two files serve tree's --max-entries 1 cut.
	zeroWriteFile(t, cutDir, "a.txt", strings.Repeat("x", 1024*1024+1))
	zeroWriteFile(t, cutDir, "b.txt", "world\n")

	notRepo := t.TempDir()
	resolved, err := filepath.EvalSymlinks(notRepo)
	if err != nil {
		t.Fatal(err)
	}

	checkboxFree := zeroWriteFile(t, t.TempDir(), "notes.md", "# Nothing to do here\n")

	unnumbered := t.TempDir()
	zeroWriteFile(t, unnumbered, "notes.txt", "x\n")

	missing := filepath.Join(t.TempDir(), "gone.txt")

	emptyDir := t.TempDir()

	return map[string][]helpDriftRun{
		"grep":        {{args: []string{"grep", "absent", searchDir}}},
		"multigrep":   {{args: []string{"multigrep", "--path", searchDir, "--keywords", "absent"}}},
		"catfiles":    {{args: []string{"catfiles", cutDir, "--max-size", "1"}}},
		"git-changes": {{args: []string{"git-changes"}, wantCode: 1, chdir: resolved}},
		"count":       {{args: []string{"count", "--path", checkboxFree, "--mode", "checkboxes"}}},
		"highest":     {{args: []string{"highest", "--path", unnumbered}}},
		"multiexists": {
			{args: []string{"multiexists", missing}, wantCode: 1},
			{args: []string{"multiexists", missing, "--no-fail"}},
		},
		"tree": {
			{args: []string{"tree", "--path", emptyDir}},
			{args: []string{"tree", "--path", cutDir, "--max-entries", "1"}},
		},
		"stats":          {{args: []string{"stats", "--path", emptyDir}}},
		"discover-tests": {{args: []string{"discover-tests", "--path", emptyDir}}},
		"detect":         {{args: []string{"detect", "--path", emptyDir}}},
	}
}

// readmeHelpBullet returns the Limits bullet that lists the help[] carriers.
// A missing or renamed bullet fails the caller rather than matching against "".
func readmeHelpBullet(t *testing.T) string {
	t.Helper()
	for _, line := range strings.Split(readmeFileSection(t, "Limits"), "\n") {
		if strings.HasPrefix(line, "- `help[]`") {
			return line
		}
	}
	t.Fatal("README.md ## Limits has no bullet starting with - `help[]`")
	return ""
}

// readmeHelpNames extracts the command names from the bullet: every backticked
// token that is not the key itself or a flag, plus grep and multigrep, whose
// entry is the plain phrase "empty grep or multigrep" the mirror test pins.
func readmeHelpNames(t *testing.T, bullet string) []string {
	t.Helper()
	set := map[string]bool{}
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(bullet, -1) {
		tok := m[1]
		if tok == "help[]" || strings.HasPrefix(tok, "--") {
			continue
		}
		set[tok] = true
	}
	if !strings.Contains(strings.ToLower(bullet), "empty grep or multigrep") {
		t.Errorf("the help[] bullet no longer names grep and multigrep via the phrase \"empty grep or multigrep\": %s", bullet)
	} else {
		set["grep"] = true
		set["multigrep"] = true
	}
	var names []string
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Defends epic 22 T6's done-when: removing a command's help[] fails here. The
// README bullet, the fixture table and the commands' actual output are three
// lists of the same carriers; this test compares all three. A name added to
// the README without a fixture (or a fixture without a README name) fails the
// set comparison; a command that stops emitting help[] on its empty fixture
// fails the run. The audit's principle-9 bullet must name the same commands,
// so the three documents cannot drift apart one reword at a time.
func TestReadmeHelpListMatchesTheCommandsThatEmitIt(t *testing.T) {
	bullet := readmeHelpBullet(t)
	named := readmeHelpNames(t, bullet)
	fixtures := helpDriftFixtures(t)

	var want []string
	for cmd := range fixtures {
		want = append(want, cmd)
	}
	sort.Strings(want)
	if strings.Join(named, ",") != strings.Join(want, ",") {
		t.Errorf("README help[] carriers = %v; the commands with empty-result fixtures are %v; the bullet and the table must name the same commands", named, want)
	}

	for _, cmd := range want {
		for _, run := range fixtures[cmd] {
			restore := func() {}
			if run.chdir != "" {
				original, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Chdir(run.chdir); err != nil {
					t.Fatal(err)
				}
				restore = func() { _ = os.Chdir(original) }
				t.Cleanup(func() { restore() })
			}
			code, stdout, _ := runCLI(t, append(append([]string(nil), run.args...), "--json")...)
			if code != run.wantCode {
				t.Errorf("%v --json exited %d, want %d:\n%s", run.args, code, run.wantCode, stdout)
				restore()
				continue
			}
			if help, ok := jsonHelp(t, stdout); !ok || len(help) == 0 {
				t.Errorf("%s: %v --json carries no help[] (present %v); the README Limits bullet says it does:\n%s", cmd, run.args, ok, stdout)
			}
			code, toon, _ := runCLI(t, append(append([]string(nil), run.args...), "--axi")...)
			if code != run.wantCode || !hasHelpKey(toon) {
				t.Errorf("%s: %v --axi exited %d (want %d) or carries no help block:\n%s", cmd, run.args, code, run.wantCode, toon)
			}
			restore()
		}
	}

	b, err := os.ReadFile(filepath.Join(repoRootDir, "docs", "axi-audit.md"))
	if err != nil {
		t.Fatal(err)
	}
	auditBullet := ""
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "- **`help[]` is scoped, not universal") {
			auditBullet = line
			break
		}
	}
	if auditBullet == "" {
		t.Fatal("docs/axi-audit.md has no `- **`help[]` is scoped, not universal` bullet")
	}
	for _, cmd := range want {
		if !strings.Contains(auditBullet, "`"+cmd+"`") {
			t.Errorf("the audit's help[] scope bullet does not name `%s`; it must list the same carriers as the README", cmd)
		}
	}
}

// Defends the entry's discoverability: ## Documentation must link the YAML
// entry, not the deleted prose draft (whose absence another guard checks).
func TestReadmeDocumentationLinksTheCatalogEntry(t *testing.T) {
	doc := readmeFileSection(t, "Documentation")
	if !strings.Contains(doc, "](docs/axi-catalog-entry.yaml)") {
		t.Errorf("README.md ## Documentation does not link docs/axi-catalog-entry.yaml")
	}
}

// Defends epic 33 T5: setup --uninstall exists, so the README must not keep
// telling users that setup cannot remove what it wrote. The old Limits
// sentence must stay gone from the whole file, and the setup bullet in
// ## Limits must say what --uninstall keeps instead.
func TestReadmeLimitsDescribeSetupUninstall(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRootDir, "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	if strings.Contains(strings.ToLower(string(b)), "does not remove agent configuration") {
		t.Error("README.md still says setup does not remove agent configuration; setup --uninstall removes it")
	}

	bullet := ""
	for _, line := range strings.Split(readmeFileSection(t, "Limits"), "\n") {
		if strings.HasPrefix(line, "- `setup --uninstall`") {
			bullet = line
			break
		}
	}
	if bullet == "" {
		t.Fatal("README.md ## Limits has no bullet starting with - `setup --uninstall`")
	}
	for _, p := range []string{"skipped", "features", "hooks = true"} {
		if !strings.Contains(bullet, p) {
			t.Errorf("README.md ## Limits setup bullet does not state %q:\n%s", p, bullet)
		}
	}
}

// readmeGitignoreBullet returns the Limits bullet that states the .gitignore
// rule. A missing or renamed bullet fails the caller rather than matching "".
func readmeGitignoreBullet(t *testing.T) string {
	t.Helper()
	for _, line := range strings.Split(readmeFileSection(t, "Limits"), "\n") {
		if strings.HasPrefix(line, "- `grep`") && strings.Contains(line, ".gitignore") {
			return line
		}
	}
	t.Fatal("README.md ## Limits has no bullet starting with - `grep` that states the .gitignore rule")
	return ""
}

// Defends epic 35 T6: the README used to say "search and directory commands
// respect .gitignore", which over-claimed (discover-tests, detect and highest
// read no .gitignore) and never said which files are read. The bullet must
// name exactly the commands that follow the rule, say the repository's
// .gitignore files are read from the root down, and say .git/info/exclude and
// the global excludes file are not, so removing or rewording the sentence
// fails here. Epic 35 F1 closed the gap the bullet used to state: each walk
// now reads the .gitignore of every directory it enters, and not of one the
// rules ignore, so the bullet must say both.
func TestReadmeLimitsStateTheGitignoreRule(t *testing.T) {
	bullet := readmeGitignoreBullet(t)
	for _, p := range []string{
		"`.gitignore` file",
		"root down to the searched path",
		"each one below it as they enter its directory",
		"A directory the rules ignore is not entered",
		"`.git/info/exclude`",
		"global excludes",
		"`--no-gitignore`",
		// The root is found from the searched path itself upward: searching
		// the repository root, which holds .git, is the common case.
		"at or above the searched path",
		// tree also excludes .git through its default excludes, so
		// --no-gitignore alone does not list .git there.
		"`--no-default-excludes`",
		"exit 1",
	} {
		if !strings.Contains(bullet, p) {
			t.Errorf("README.md ## Limits .gitignore bullet does not state %q:\n%s", p, bullet)
		}
	}

	followers := []string{"catfiles", "count", "grep", "multigrep", "stats", "tree"}
	for _, cmd := range followers {
		if !strings.Contains(bullet, "`"+cmd+"`") {
			t.Errorf("README.md ## Limits .gitignore bullet does not name `%s`, which follows the rule:\n%s", cmd, bullet)
		}
	}
	for _, cmd := range []string{"discover-tests", "detect", "highest"} {
		if !strings.Contains(bullet, "`"+cmd+"`") {
			t.Errorf("README.md ## Limits .gitignore bullet does not name `%s` as a command that reads no .gitignore:\n%s", cmd, bullet)
		}
	}

	// The bullet's two lists must match what each command's own help says,
	// so a command that gains or loses the rule fails here, not in a search.
	root := NewRootCmd()
	for _, c := range []struct {
		names   []string
		follows bool
	}{{followers, true}, {[]string{"discover-tests", "detect", "highest"}, false}} {
		for _, name := range c.names {
			cmd, _, err := root.Find([]string{name})
			if err != nil || cmd.Name() != name {
				t.Errorf("README names `%s`, but it is not a command", name)
				continue
			}
			if got := strings.Contains(cmd.Long+cmd.Example, "gitignore"); got != c.follows {
				t.Errorf("README says `%s` follows the .gitignore rule = %v, but its help mentions gitignore = %v", name, c.follows, got)
			}
		}
	}
}
