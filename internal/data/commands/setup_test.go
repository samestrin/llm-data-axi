package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
	toon "github.com/toon-format/toon-go"
)

// Every test here runs setup against real files in t.TempDir(), with HOME
// pointed at a second, separate temp dir. setup is the one command in this
// repository that writes outside an explicit target the caller named in full,
// and the file it writes has a twin under the home directory that changes what
// every Claude Code session on the machine does. So each test also checks the
// home directory is still empty afterwards.

// setupEnv returns a project dir and a guarded HOME, both with symlinks
// resolved (AGENTS.md: never mix a real path with a raw t.TempDir() path).
func setupEnv(t *testing.T) (project, home string) {
	t.Helper()
	project = evalTemp(t)
	home = evalTemp(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() { assertEmptyDir(t, home) })
	stubBinary(t, true, "/usr/local/bin/llm-data")
	return project, home
}

// stubBinary fixes what setup sees of the running binary: whether llm-data
// is on PATH, and where the binary itself lives. Without it the hook command
// would depend on the machine running the tests (AGENTS.md: a local number
// and a CI number must not disagree).
func stubBinary(t *testing.T, onPath bool, exe string) {
	t.Helper()
	oldLook, oldExe := setupLookPath, setupExecutable
	t.Cleanup(func() { setupLookPath, setupExecutable = oldLook, oldExe })
	setupLookPath = func(name string) (string, error) {
		if !onPath {
			return "", fmt.Errorf("exec: %q: executable file not found in $PATH", name)
		}
		return exe, nil
	}
	setupExecutable = func() (string, error) {
		if exe == "" {
			return "", fmt.Errorf("executable path unknown")
		}
		return exe, nil
	}
}

func evalTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	if len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("setup touched the home directory %s: %v", dir, names)
	}
}

// runSetupCmd drives a fresh setup command and returns stdout and the error.
func runSetupCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newSetupCmd()
	cmd.SilenceUsage = true // as under the root
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetIn(strings.NewReader("")) // a prompt would read EOF, not hang
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// setupErrorResult recovers the result fields carried by an apply failure.
// Root prints these fields in its single error document; direct command tests
// inspect the same payload without intercepting that write.
func setupErrorResult(t *testing.T, err error) SetupResult {
	t.Helper()
	var fields output.FieldsError
	if !errors.As(err, &fields) {
		t.Fatalf("apply error carries no SetupResult fields: %v", err)
	}
	raw, marshalErr := json.Marshal(fields.ErrorFields())
	if marshalErr != nil {
		t.Fatalf("marshal apply error fields: %v", marshalErr)
	}
	var res SetupResult
	if unmarshalErr := json.Unmarshal(raw, &res); unmarshalErr != nil {
		t.Fatalf("decode apply error fields: %v\n%s", unmarshalErr, raw)
	}
	return res
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// snapshot maps every regular file under dir to its bytes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files[p] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func settingsPath(project string) string {
	return filepath.Join(project, ".claude", "settings.json")
}

func skillPath(project string) string {
	return filepath.Join(project, ".claude", "skills", "llm-data", "SKILL.md")
}

// sessionStartCommands returns every hook command under hooks.SessionStart.
func sessionStartCommands(t *testing.T, raw []byte) []string {
	t.Helper()
	var s struct {
		Hooks struct {
			SessionStart []struct {
				Hooks []struct {
					Type    string `json:"type"`
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"SessionStart"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("settings.json is not valid JSON: %v\n%s", err, raw)
	}
	var cmds []string
	for _, g := range s.Hooks.SessionStart {
		for _, h := range g.Hooks {
			if h.Type != "command" {
				t.Errorf("hook type = %q, want command", h.Type)
			}
			cmds = append(cmds, h.Command)
		}
	}
	return cmds
}

// Defends the command's whole purpose: both files exist afterwards with the
// content Claude Code needs, and the output names each path it wrote.
func TestSetupWritesHookAndSkill(t *testing.T) {
	project, _ := setupEnv(t)

	out, err := runSetupCmd(t, "--path", project)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	cmds := sessionStartCommands(t, readFile(t, settingsPath(project)))
	if len(cmds) != 1 || cmds[0] != setupHookCommand {
		t.Errorf("SessionStart commands = %v, want [%q]", cmds, setupHookCommand)
	}

	skill := string(readFile(t, skillPath(project)))
	if !strings.HasPrefix(skill, "---\nname: llm-data\ndescription: ") {
		t.Errorf("SKILL.md lacks the name/description frontmatter Claude Code needs:\n%s", skill)
	}
	if !strings.Contains(skill, "llm-data grep") {
		t.Errorf("SKILL.md does not tell the agent how to use llm-data:\n%s", skill)
	}

	for _, want := range []string{
		"wrote " + filepath.Join(".claude", "settings.json"),
		"wrote " + filepath.Join(".claude", "skills", "llm-data", "SKILL.md"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not report %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, project) {
		t.Errorf("output does not name the project directory %s:\n%s", project, out)
	}
}

// Defends idempotency: a second run must not rewrite a single byte (not even
// reformat the JSON), must not append the hook twice, and must say that it did
// nothing rather than print the same "wrote" lines as the first run.
func TestSetupSecondRunChangesNothingAndSaysSo(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("first run: %v", err)
	}
	before := snapshot(t, project)
	stBefore, _ := os.Stat(settingsPath(project))

	out, err := runSetupCmd(t, "--path", project)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}

	after := snapshot(t, project)
	if len(after) != len(before) {
		t.Errorf("second run changed the file set: %d -> %d files", len(before), len(after))
	}
	for p, b := range before {
		if after[p] != b {
			t.Errorf("second run changed %s", p)
		}
	}
	stAfter, _ := os.Stat(settingsPath(project))
	if !stAfter.ModTime().Equal(stBefore.ModTime()) {
		t.Errorf("second run rewrote settings.json (mtime changed) even though its bytes did not")
	}
	if strings.Contains(out, "wrote") {
		t.Errorf("second run claims to have written something:\n%s", out)
	}
	if !strings.Contains(out, "unchanged "+filepath.Join(".claude", "settings.json")) ||
		!strings.Contains(out, "already set up") {
		t.Errorf("second run does not say it changed nothing:\n%s", out)
	}
}

// Defends "merging, never overwriting other keys": an existing settings file
// keeps every key, its own SessionStart hooks, its key order and its string
// bytes; only our hook group is appended.
func TestSetupPreservesExistingSettings(t *testing.T) {
	project, _ := setupEnv(t)
	existing := `{
  "permissions": {"allow": ["Bash(make test:*)"]},
  "model": "opus",
  "env": {"BIG": 12345678901234567890},
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "a && b <x>"}]}],
    "SessionStart": [{"hooks": [{"type": "command", "command": "echo hi"}]}]
  }
}
`
	if err := os.MkdirAll(filepath.Dir(settingsPath(project)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(project), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("setup: %v", err)
	}
	got := readFile(t, settingsPath(project))

	cmds := sessionStartCommands(t, got)
	if len(cmds) != 2 || cmds[0] != "echo hi" || cmds[1] != setupHookCommand {
		t.Errorf("SessionStart commands = %v, want [echo hi %s]", cmds, setupHookCommand)
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"permissions", "model", "env", "hooks"} {
		if _, ok := m[k]; !ok {
			t.Errorf("key %q was dropped:\n%s", k, got)
		}
	}
	s := string(got)
	for _, want := range []string{
		`"Bash(make test:*)"`,
		`"model": "opus"`,
		`12345678901234567890`, // not rounded through float64
		`"a && b <x>"`,         // not HTML-escaped to \u0026
		`"PreToolUse"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("settings.json lost %s:\n%s", want, s)
		}
	}
	order := []string{`"permissions"`, `"model"`, `"env"`, `"hooks"`}
	last := -1
	for _, k := range order {
		i := strings.Index(s, k)
		if i < last {
			t.Errorf("key order changed; want %v:\n%s", order, s)
			break
		}
		last = i
	}

	// And the merged file is itself stable under a second run.
	before := string(got)
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if after := string(readFile(t, settingsPath(project))); after != before {
		t.Errorf("second run over merged settings changed it:\n%s\n---\n%s", before, after)
	}
}

// Defends --dry-run: it reports what it would write and writes nothing, not
// even the .claude directory.
func TestSetupDryRunWritesNothing(t *testing.T) {
	project, _ := setupEnv(t)

	out, err := runSetupCmd(t, "--path", project, "--dry-run")
	if err != nil {
		t.Fatalf("setup --dry-run: %v", err)
	}
	assertEmptyDir(t, project)
	if !strings.Contains(out, "would write "+filepath.Join(".claude", "settings.json")) {
		t.Errorf("dry run does not say what it would write:\n%s", out)
	}
	if strings.Contains(out, "wrote ") {
		t.Errorf("dry run claims it wrote something:\n%s", out)
	}
}

// Defends --dry-run over an existing settings file: the file is untouched.
func TestSetupDryRunLeavesExistingSettingsAlone(t *testing.T) {
	project, _ := setupEnv(t)
	existing := []byte(`{"model":"opus"}`)
	if err := os.MkdirAll(filepath.Dir(settingsPath(project)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(project), existing, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runSetupCmd(t, "--path", project, "--dry-run"); err != nil {
		t.Fatalf("setup --dry-run: %v", err)
	}
	if got := readFile(t, settingsPath(project)); !bytes.Equal(got, existing) {
		t.Errorf("dry run changed settings.json:\n%s", got)
	}
	if _, err := os.Stat(skillPath(project)); !os.IsNotExist(err) {
		t.Errorf("dry run created the skill file (stat err %v)", err)
	}
}

// Defends "~/.claude is out of scope": run in the home directory itself, the
// project's .claude/settings.json IS the user-wide one. setup must refuse and
// write nothing, rather than install a hook into every session on the machine.
//
// The error also names every directory setup refuses to touch, not just the two
// it used to: a user running setup in $HOME is running it somewhere all three
// live, and a message naming only ~/.claude and ~/.codex left the OpenCode one
// unmentioned in the one place a user would read it.
func TestSetupRefusesTheHomeDirectory(t *testing.T) {
	_, home := setupEnv(t)

	_, err := runSetupCmd(t, "--path", home)
	if err == nil {
		t.Fatal("setup in the home directory succeeded; want an error")
	}
	if !strings.Contains(err.Error(), "home directory") {
		t.Errorf("error does not say why: %v", err)
	}
	for _, dir := range []string{"~/.claude", "~/.codex", "~/.config/opencode"} {
		if !strings.Contains(err.Error(), dir) {
			t.Errorf("error does not name %s, the user-wide directory setup never writes: %v", dir, err)
		}
	}
	// setupEnv's cleanup asserts home is still empty.
}

// Defends project-local writes against a symlink: a .claude directory that
// links out of the project (commonly to ~/.claude) must not be written
// through.
func TestSetupRefusesASymlinkOutOfTheProject(t *testing.T) {
	project, _ := setupEnv(t)
	outside := evalTemp(t)
	if err := os.Symlink(outside, filepath.Join(project, ".claude")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	_, err := runSetupCmd(t, "--path", project)
	if err == nil {
		t.Fatal("setup wrote through a symlink out of the project; want an error")
	}
	if !strings.Contains(err.Error(), "outside the project") {
		t.Errorf("error does not say why: %v", err)
	}
	assertEmptyDir(t, outside)
}

// Defends against reporting success over a settings file setup cannot merge:
// it must fail, leave the file byte-identical, and not write the skill either
// (no half-finished setup).
func TestSetupRefusesUnmergeableSettings(t *testing.T) {
	cases := map[string]string{
		"not json":             `{"model": `,
		"array":                `[]`,
		"null":                 `null`,
		"empty":                ``,
		"trailing data":        `{} {}`,
		"hooks not object":     `{"hooks": []}`,
		"SessionStart not arr": `{"hooks": {"SessionStart": {}}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			project, _ := setupEnv(t)
			if err := os.MkdirAll(filepath.Dir(settingsPath(project)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(settingsPath(project), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := runSetupCmd(t, "--path", project); err == nil {
				t.Fatal("setup succeeded over an unmergeable settings.json")
			}
			if got := string(readFile(t, settingsPath(project))); got != content {
				t.Errorf("settings.json was changed:\n%s", got)
			}
			if _, err := os.Stat(skillPath(project)); !os.IsNotExist(err) {
				t.Errorf("skill was written despite the failure (stat err %v)", err)
			}
		})
	}
}

// Defends a missing --path from being created silently: a typo must fail,
// not set up a fresh directory nobody asked for.
func TestSetupMissingPathFails(t *testing.T) {
	project, _ := setupEnv(t)
	missing := filepath.Join(project, "nope")
	if _, err := runSetupCmd(t, "--path", missing); err == nil {
		t.Fatal("setup on a missing path succeeded")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("setup created the missing path (stat err %v)", err)
	}
}

// Defends machine-readable output: --json and --axi carry each path and its
// status, so an agent can tell a first run from a no-op without parsing prose.
func TestSetupStructuredOutput(t *testing.T) {
	project, _ := setupEnv(t)

	out, err := runSetupCmd(t, "--path", project, "--json")
	if err != nil {
		t.Fatalf("setup --json: %v", err)
	}
	var res SetupResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, out)
	}
	if !res.Changed || len(res.Files) != 2 || res.Files[0].Status != "wrote" ||
		res.Files[0].Path != filepath.Join(".claude", "settings.json") {
		t.Errorf("first run JSON = %+v", res)
	}

	withAXI(t)
	out, err = runSetupCmd(t, "--path", project)
	if err != nil {
		t.Fatalf("setup --axi: %v", err)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("--axi emitted JSON:\n%s", out)
	}
	if !strings.Contains(out, "unchanged") || strings.Contains(out, "wrote") {
		t.Errorf("--axi second run does not report unchanged:\n%s", out)
	}
}

// committedSkillPath locates skills/llm-data/SKILL.md from this test file,
// the way tests/mcp_integration finds the module root, so the check does not
// depend on the working directory the test binary was launched from.
func committedSkillPath(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this test file")
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(thisFile))))
	return filepath.Join(root, "skills", "llm-data", "SKILL.md")
}

// Defends the committed installable skill (skills/llm-data/SKILL.md, what
// `npx skills add samestrin/llm-data-axi --skill llm-data` installs) against
// drifting from the text setup writes: one byte changed on either side must
// fail here, so an installed skill and a setup-written skill can never teach
// an agent different things. The install path itself needs the network and
// is out of scope (epic 09 advisory); byte agreement is what this repo proves.
func TestCommittedSkillMatchesSetup(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("setup: %v", err)
	}
	written := readFile(t, skillPath(project))
	committed := readFile(t, committedSkillPath(t))

	if !bytes.Equal(committed, written) {
		t.Errorf("skills/llm-data/SKILL.md differs from the skill setup writes\ncommitted (%d bytes):\n%s\nsetup wrote (%d bytes):\n%s",
			len(committed), committed, len(written), written)
	}
}

// Defends the front matter that makes the committed file an installable
// skill: the skills CLI reads name and description from it, and a file
// without them installs as nothing.
func TestCommittedSkillFrontMatter(t *testing.T) {
	s := string(readFile(t, committedSkillPath(t)))
	lines := strings.Split(s, "\n")
	if len(lines) < 4 || lines[0] != "---" || lines[1] != "name: llm-data" {
		t.Fatalf("committed SKILL.md must open with --- and name: llm-data front matter:\n%s", s)
	}
	if !strings.HasPrefix(lines[2], "description: ") || strings.TrimSpace(strings.TrimPrefix(lines[2], "description: ")) == "" {
		t.Errorf("committed SKILL.md front matter has no description:\n%s", s)
	}
	closed := false
	for _, l := range lines[3:] {
		if l == "---" {
			closed = true
			break
		}
	}
	if !closed {
		t.Errorf("committed SKILL.md front matter is never closed with ---:\n%s", s)
	}
}

// Defends registration: setup is reachable from the root command (the plan
// keeps registration in setup.go so root.go is not edited).
func TestSetupIsRegistered(t *testing.T) {
	for _, c := range NewRootCmd().Commands() {
		if c.Name() == "setup" {
			return
		}
	}
	t.Error("setup is not registered on the root command")
}

// Defends the installed skill against naming commands that do not exist: it
// said `llm-data yaml get|set|list` long after `yaml list` was removed, so
// every agent that installed the skill was taught a command that fails. The
// test runs setup and reads the SKILL.md it writes, and the Cobra registry is
// the oracle: each backticked `llm-data ...` span must resolve, word by word,
// to registered commands, and an a|b|c list of subcommands must name exactly
// the ones registered, so a subcommand added later cannot go unmentioned.
func TestSkillNamesOnlyRealCommands(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	problems, spans := skillCommandProblems(NewRootCmd(), string(readFile(t, skillPath(project))))
	if spans == 0 {
		t.Fatal("found no `llm-data ...` spans in the installed skill; the parser is broken")
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// Defends TestSkillNamesOnlyRealCommands against passing vacuously: the
// checker must reject the stale `yaml list` it was written for, and a
// subcommand list that leaves a registered subcommand out.
func TestSkillCommandProblemsRejectsStaleReferences(t *testing.T) {
	root := NewRootCmd()
	restoreOutputMode(t)
	for _, text := range []string{
		"Use `llm-data yaml get|set|multiget|multiset|list` here.",
		"Use `llm-data yaml list <file>` here.",
		"Use `llm-data yaml get|set` here.",
		"Use `llm-data nosuchcommand` here.",
	} {
		if problems, _ := skillCommandProblems(root, text); len(problems) == 0 {
			t.Errorf("checker accepted %q", text)
		}
	}
	if problems, spans := skillCommandProblems(root, "Use `llm-data yaml get|set|multiget|multiset` here."); len(problems) != 0 || spans != 1 {
		t.Errorf("checker rejected the real yaml subcommands: %v (spans %d)", problems, spans)
	}
}

// skillCommandProblems checks every backticked `llm-data ...` span in text
// against the commands registered under root, returning one message per
// problem and the number of spans it checked.
func skillCommandProblems(root *cobra.Command, text string) (problems []string, spans int) {
	for i, part := range strings.Split(text, "`") {
		if i%2 == 0 || !strings.HasPrefix(part, "llm-data ") {
			continue
		}
		spans++
		cmd := root
		for _, word := range strings.Fields(part)[1:] {
			if strings.HasPrefix(word, "-") || strings.HasPrefix(word, "<") {
				break
			}
			subs := map[string]*cobra.Command{}
			for _, c := range cmd.Commands() {
				if c.IsAvailableCommand() {
					subs[c.Name()] = c
				}
			}
			named := strings.Split(word, "|")
			for _, n := range named {
				if subs[n] == nil {
					problems = append(problems, fmt.Sprintf("skill names %q, but %q has no subcommand %q", part, cmd.CommandPath(), n))
				}
			}
			if len(named) > 1 && len(named) != len(subs) {
				problems = append(problems, fmt.Sprintf("skill lists %q under %q, but it registers %d subcommands", word, cmd.CommandPath(), len(subs)))
			}
			if len(named) > 1 || subs[word] == nil {
				break
			}
			cmd = subs[word]
		}
	}
	return problems, spans
}

// writeSettings seeds .claude/settings.json with content.
func writeSettings(t *testing.T, project, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(settingsPath(project)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(project), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Defends the absolute-path fallback: a binary that is not on PATH must not
// be registered as a bare `llm-data`, which the session would fail to run
// while setup reported success.
func TestSetupFallsBackToAbsolutePathOffPATH(t *testing.T) {
	project, _ := setupEnv(t)
	stubBinary(t, false, "/opt/tools/llm-data")

	out, err := runSetupCmd(t, "--path", project)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	cmds := sessionStartCommands(t, readFile(t, settingsPath(project)))
	if len(cmds) != 1 || cmds[0] != "/opt/tools/llm-data" {
		t.Errorf("SessionStart commands = %v, want [/opt/tools/llm-data]", cmds)
	}
	if !strings.Contains(out, "hook: /opt/tools/llm-data") {
		t.Errorf("output does not say which hook command it registered:\n%s", out)
	}
}

// Defends repair: after the binary moves, the hook setup wrote earlier points
// at nothing. A second setup must rewrite that one command in place, not add
// a second hook beside it and not leave the stale one, and must keep every
// other hook. A third run then changes nothing.
func TestSetupRepairsHookAfterBinaryMoves(t *testing.T) {
	project, _ := setupEnv(t)
	writeSettings(t, project, `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo hi"}]}]}}`)

	stubBinary(t, false, "/old/place/llm-data")
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("first run: %v", err)
	}
	stubBinary(t, false, "/new/place/llm-data")
	out, err := runSetupCmd(t, "--path", project)
	if err != nil {
		t.Fatalf("run after the move: %v", err)
	}
	cmds := sessionStartCommands(t, readFile(t, settingsPath(project)))
	if len(cmds) != 2 || cmds[0] != "echo hi" || cmds[1] != "/new/place/llm-data" {
		t.Errorf("SessionStart commands = %v, want [echo hi /new/place/llm-data]", cmds)
	}
	if !strings.Contains(out, "wrote "+filepath.Join(".claude", "settings.json")) {
		t.Errorf("repair run does not report the rewrite:\n%s", out)
	}

	before := snapshot(t, project)
	out, err = runSetupCmd(t, "--path", project)
	if err != nil {
		t.Fatalf("third run: %v", err)
	}
	if strings.Contains(out, "wrote") {
		t.Errorf("run after the repair claims to have written something:\n%s", out)
	}
	for p, b := range snapshot(t, project) {
		if before[p] != b {
			t.Errorf("run after the repair changed %s", p)
		}
	}
}

// Defends repair in both directions between the bare command and an absolute
// path: llm-data dropping off PATH must turn a bare hook into the absolute
// path, and llm-data arriving on PATH must turn it back.
func TestSetupRepairsBetweenBareAndAbsolute(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("on PATH: %v", err)
	}
	stubBinary(t, false, "/home/me/go/bin/llm-data")
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("off PATH: %v", err)
	}
	if cmds := sessionStartCommands(t, readFile(t, settingsPath(project))); len(cmds) != 1 || cmds[0] != "/home/me/go/bin/llm-data" {
		t.Errorf("off PATH: SessionStart commands = %v, want [/home/me/go/bin/llm-data]", cmds)
	}
	stubBinary(t, true, "/usr/local/bin/llm-data")
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("back on PATH: %v", err)
	}
	if cmds := sessionStartCommands(t, readFile(t, settingsPath(project))); len(cmds) != 1 || cmds[0] != "llm-data" {
		t.Errorf("back on PATH: SessionStart commands = %v, want [llm-data]", cmds)
	}
}

// Defends other people's hooks from "repair": only a command that is exactly
// llm-data (bare, or an absolute path to a binary named llm-data) is ours. A
// hook that runs llm-data with arguments, or another program, is left alone.
func TestSetupRepairLeavesForeignHooksAlone(t *testing.T) {
	project, _ := setupEnv(t)
	writeSettings(t, project, `{"hooks": {"SessionStart": [{"hooks": [
		{"type": "command", "command": "llm-data grep TODO ."},
		{"type": "command", "command": "bin/llm-data"},
		{"type": "command", "command": "./llm-data"},
		{"type": "command", "command": "/usr/bin/llm-data-mcp"},
		{"type": "command", "command": "echo llm-data"}
	]}]}}`)
	stubBinary(t, false, "/opt/llm-data")
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("setup: %v", err)
	}
	cmds := sessionStartCommands(t, readFile(t, settingsPath(project)))
	want := []string{"llm-data grep TODO .", "bin/llm-data", "./llm-data", "/usr/bin/llm-data-mcp", "echo llm-data", "/opt/llm-data"}
	if strings.Join(cmds, "\n") != strings.Join(want, "\n") {
		t.Errorf("SessionStart commands = %q, want %q", cmds, want)
	}
}

// Defends against a session that runs the home view twice: two llm-data
// hooks (one stale, one current) collapse to the current one, and a group
// left empty by that is removed rather than kept as an empty hook list.
func TestSetupRepairDropsDuplicateHooks(t *testing.T) {
	project, _ := setupEnv(t)
	writeSettings(t, project, `{"hooks": {"SessionStart": [
		{"hooks": [{"type": "command", "command": "/gone/llm-data"}]},
		{"hooks": [{"type": "command", "command": "echo hi"}, {"type": "command", "command": "llm-data"}]},
		{"hooks": [{"type": "command", "command": "llm-data"}]}
	]}}`)
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("setup: %v", err)
	}
	raw := readFile(t, settingsPath(project))
	cmds := sessionStartCommands(t, raw)
	if len(cmds) != 2 || cmds[0] != "llm-data" || cmds[1] != "echo hi" {
		t.Errorf("SessionStart commands = %v, want [llm-data echo hi]", cmds)
	}
	var s struct {
		Hooks struct {
			SessionStart []json.RawMessage `json:"SessionStart"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Hooks.SessionStart) != 2 {
		t.Errorf("SessionStart has %d groups, want 2 (the emptied one removed):\n%s", len(s.Hooks.SessionStart), raw)
	}
}

// Defends a binary path with a space in it: the hook is run by a shell, so an
// unquoted path would split into a command that does not exist. The quoted
// form must also be recognised as ours on the next run.
func TestSetupQuotesAPathWithSpaces(t *testing.T) {
	project, _ := setupEnv(t)
	stubBinary(t, false, "/Users/me/My Tools/llm-data")
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if cmds := sessionStartCommands(t, readFile(t, settingsPath(project))); len(cmds) != 1 || cmds[0] != "'/Users/me/My Tools/llm-data'" {
		t.Errorf("SessionStart commands = %v, want ['/Users/me/My Tools/llm-data']", cmds)
	}
	out, err := runSetupCmd(t, "--path", project)
	if err != nil || strings.Contains(out, "wrote") {
		t.Errorf("second run over a quoted path was not a no-op (err %v):\n%s", err, out)
	}
	stubBinary(t, false, "/opt/llm-data")
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("after move: %v", err)
	}
	if cmds := sessionStartCommands(t, readFile(t, settingsPath(project))); len(cmds) != 1 || cmds[0] != "/opt/llm-data" {
		t.Errorf("quoted stale path was not repaired: %v", cmds)
	}
}

// Defends against registering a relative executable as a hook: the session's
// working directory is not necessarily setup's, so the command may point at
// nothing. Setup must fail and write nothing rather than report success.
func TestSetupFailsWhenExecutablePathIsRelative(t *testing.T) {
	project, _ := setupEnv(t)
	stubBinary(t, false, "bin/llm-data")

	_, err := runSetupCmd(t, "--path", project)
	if err == nil {
		t.Fatal("setup succeeded with a relative executable path")
	}
	assertEmptyDir(t, project)
}

// Defends the fallback registration against a binary setup would not
// recognise as its own, and against a `go run` build Go deletes on exit.
// Off PATH, setup writes this binary's absolute path as the hook; a later run
// only owns paths ending in llm-data or llm-data.exe, so a renamed binary
// added a second hook beside the first, and a go-build path registered a
// hook that pointed at nothing once the run ended. Both must fail and write
// nothing.
func TestSetupRefusesAFallbackHookItWouldNotOwn(t *testing.T) {
	goBuild := filepath.Join(os.TempDir(), "go-build123456789", "b001", "exe", "llm-data")
	for _, c := range []struct{ exe, why string }{
		{"/opt/tools/llm-data-v2", "llm-data-v2"},
		{"/opt/tools/ld", "ld"},
		{goBuild, "go run"},
	} {
		t.Run(c.exe, func(t *testing.T) {
			for _, args := range [][]string{nil, {"--dry-run"}, {"--target", "claude,codex,opencode"}} {
				project, _ := setupEnv(t)
				stubBinary(t, false, c.exe)
				out, err := runSetupCmd(t, append([]string{"--path", project}, args...)...)
				if err == nil {
					t.Fatalf("setup %v succeeded registering %s:\n%s", args, c.exe, out)
				}
				if !strings.Contains(err.Error(), c.why) {
					t.Errorf("error does not say why (want %q): %v", c.why, err)
				}
				assertEmptyDir(t, project)
			}
		})
	}
}

// Defends the go run check where the temp dir is a symlink, as /var is on
// macOS: os.TempDir() names the link while the binary's path names the real
// directory, so a comparison of the paths as written misses it.
func TestSetupRefusesAGoRunBuildBehindASymlinkedTempDir(t *testing.T) {
	project, _ := setupEnv(t)
	real := evalTemp(t)
	link := filepath.Join(evalTemp(t), "tmp")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot create a symlink here: %v", err)
	}
	t.Setenv("TMPDIR", link)
	stubBinary(t, false, filepath.Join(real, "go-build42", "b001", "exe", "llm-data"))
	if _, err := runSetupCmd(t, "--path", project); err == nil || !strings.Contains(err.Error(), "go run") {
		t.Fatalf("setup registered a go run build behind a symlinked temp dir: %v", err)
	}
	assertEmptyDir(t, project)
}

// Defends the other side of the refusal: a canonical name off PATH still
// registers its absolute path, and a renamed binary that PATH's llm-data
// resolves to still registers the bare name, which the fallback check must
// not reach.
func TestSetupStillRegistersACanonicalOrOnPathBinary(t *testing.T) {
	for _, c := range []struct {
		onPath    bool
		exe, want string
	}{
		{false, "/opt/tools/llm-data", "/opt/tools/llm-data"},
		{false, "/opt/tools/llm-data.exe", "/opt/tools/llm-data.exe"},
		{false, filepath.Join(os.TempDir(), "tools", "llm-data"), filepath.Join(os.TempDir(), "tools", "llm-data")},
		{true, "/opt/tools/llm-data-v2", setupHookCommand},
	} {
		t.Run(c.exe, func(t *testing.T) {
			project, _ := setupEnv(t)
			stubBinary(t, c.onPath, c.exe)
			if _, err := runSetupCmd(t, "--path", project); err != nil {
				t.Fatalf("setup: %v", err)
			}
			if cmds := sessionStartCommands(t, readFile(t, settingsPath(project))); len(cmds) != 1 || cmds[0] != shellQuote(c.want) {
				t.Errorf("SessionStart commands = %v, want [%s]", cmds, shellQuote(c.want))
			}
		})
	}
}

// Defends against registering a hook nobody can run: off PATH and with no
// known path of its own, setup must fail and write nothing.
func TestSetupFailsWhenTheHookCommandCannotBeResolved(t *testing.T) {
	project, _ := setupEnv(t)
	stubBinary(t, false, "")
	_, err := runSetupCmd(t, "--path", project)
	if err == nil {
		t.Fatal("setup succeeded with no runnable hook command")
	}
	if !strings.Contains(err.Error(), "PATH") {
		t.Errorf("error does not say why: %v", err)
	}
	assertEmptyDir(t, project)
}

// Defends --dry-run over a stale hook: it reports the repair it would make
// and leaves the file byte-identical.
func TestSetupDryRunDoesNotRepair(t *testing.T) {
	project, _ := setupEnv(t)
	stale := `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "/gone/llm-data"}]}]}}`
	writeSettings(t, project, stale)
	out, err := runSetupCmd(t, "--path", project, "--dry-run")
	if err != nil {
		t.Fatalf("setup --dry-run: %v", err)
	}
	if got := string(readFile(t, settingsPath(project))); got != stale {
		t.Errorf("dry run repaired settings.json:\n%s", got)
	}
	if !strings.Contains(out, "would write "+filepath.Join(".claude", "settings.json")) {
		t.Errorf("dry run does not report the repair it would make:\n%s", out)
	}
}

// Defends the target selector: an unknown target is a usage error (exit 2)
// raised before anything is written, never accepted and ignored.
func TestSetupRejectsAnUnknownTarget(t *testing.T) {
	for _, arg := range []string{"vscode", "open-code", "claude,nope", "codex,nope", "opencode,nope", ""} {
		t.Run(arg, func(t *testing.T) {
			project, _ := setupEnv(t)
			_, err := runSetupCmd(t, "--path", project, "--target", arg)
			if err == nil {
				t.Fatalf("--target %q was accepted", arg)
			}
			if !strings.Contains(err.Error(), "--target") || !strings.Contains(err.Error(), "claude") {
				t.Errorf("error does not name the flag and the known targets: %v", err)
			}
			if got := output.ExitCodeFor(err); got != 2 {
				t.Errorf("ExitCodeFor = %d, want 2 (usage error): %v", got, err)
			}
			assertEmptyDir(t, project)
		})
	}
}

// Defends "a bare run changes nothing new": with no --target, setup registers
// Claude Code and nothing else, exactly as an explicit --target claude does;
// the structured output names the targets and the hook command.
func TestSetupDefaultTargetIsClaude(t *testing.T) {
	bare, _ := setupEnv(t)
	explicit := evalTemp(t)

	out, err := runSetupCmd(t, "--path", bare, "--json")
	if err != nil {
		t.Fatalf("bare: %v", err)
	}
	var res SetupResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, out)
	}
	if strings.Join(res.Targets, ",") != "claude" || res.Hook != "llm-data" {
		t.Errorf("bare run JSON targets=%v hook=%q, want [claude] llm-data", res.Targets, res.Hook)
	}
	if _, err := runSetupCmd(t, "--path", explicit, "--target", "claude", "--target", "claude"); err != nil {
		t.Fatalf("--target claude: %v", err)
	}

	rel := func(dir string) map[string]string {
		m := map[string]string{}
		for p, b := range snapshot(t, dir) {
			r, _ := filepath.Rel(dir, p)
			m[r] = b
		}
		return m
	}
	a, b := rel(bare), rel(explicit)
	if len(a) != 2 || len(a) != len(b) {
		t.Fatalf("bare run wrote %d files, --target claude %d; want 2 each", len(a), len(b))
	}
	for p := range a {
		if a[p] != b[p] {
			t.Errorf("%s differs between a bare run and --target claude", p)
		}
	}
}

// Defends the skill text against teaching the pre-epic-11 output contract:
// TOON is the default and --plain gives text, so an agent told to "add --axi
// for TOON" is told something that is no longer how the CLI works.
func TestSkillTextSaysTOONIsTheDefault(t *testing.T) {
	want := "Output is token-dense TOON by default; add `--plain` for text or `--json` for JSON."
	if !strings.Contains(setupSkillContent, want) {
		t.Errorf("skill text does not say %q:\n%s", want, setupSkillContent)
	}
	if strings.Contains(setupSkillContent, "Add `--axi`") {
		t.Errorf("skill text still says TOON needs --axi:\n%s", setupSkillContent)
	}
}

// assertJSONValueEqual compares JSON values rather than their encoding: setup
// is allowed to re-encode settings.json, but uninstall must not drop or change
// any value that was in the pre-setup fixture.
func assertJSONValueEqual(t *testing.T, got, want []byte) {
	t.Helper()
	decode := func(raw []byte) any {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, raw)
		}
		return v
	}
	if g, w := decode(got), decode(want); !reflect.DeepEqual(g, w) {
		t.Errorf("JSON value changed:\ngot:  %s\nwant: %s", got, want)
	}
}

// Defends uninstall over a real pre-existing project: only setup's hook and
// managed files go away. Other keys and hooks parse back to the original
// fixture, Codex's required feature switch stays enabled, and foreign hooks
// are reported as skipped rather than claimed as removals.
func TestSetupUninstallRestoresPreSetupFixture(t *testing.T) {
	project, _ := setupEnv(t)
	claudeBefore := `{
  "permissions": {"allow": ["Bash(make test:*)"]},
  "model": "opus",
  "env": {"BIG": 12345678901234567890},
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "a && b <x>"}]}],
    "SessionStart": [{"matcher": "startup", "hooks": [{"type": "command", "command": "echo claude"}]}]
  }
}
`
	codexHooksBefore := `{
  "notice": "keep this key",
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "echo codex"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "echo stop"}]}]
  }
}
`
	configBefore := "# project config\nmodel = \"o3\" # keep this comment\n\n[features] # existing flags\nweb_search = true\n\n[profiles.fast]\nmodel = \"o4-mini\"\n"
	configWant := strings.Replace(configBefore, "[features] # existing flags\n", "[features] # existing flags\nhooks = true\n", 1)
	writeSettings(t, project, claudeBefore)
	writeProjectFile(t, codexHooksPath(project), codexHooksBefore)
	writeProjectFile(t, codexConfigPath(project), configBefore)

	if _, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	out, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode", "--uninstall")
	if err != nil {
		t.Fatalf("setup --uninstall: %v", err)
	}

	assertJSONValueEqual(t, readFile(t, settingsPath(project)), []byte(claudeBefore))
	assertJSONValueEqual(t, readFile(t, codexHooksPath(project)), []byte(codexHooksBefore))
	if got := string(readFile(t, codexConfigPath(project))); got != configWant {
		t.Errorf("config.toml changed something besides retaining features.hooks=true:\ngot:\n%s\nwant:\n%s", got, configWant)
	}
	for _, path := range []string{skillPath(project), openCodePluginPath(project)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("managed file %s was not removed (stat err %v)", path, err)
		}
	}
	for _, dir := range []string{filepath.Join(project, ".claude", "skills"), filepath.Join(project, ".opencode")} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("empty setup directory %s was not removed (stat err %v)", dir, err)
		}
	}

	for _, want := range []string{
		"wrote " + filepath.Join(".claude", "settings.json"),
		"wrote " + filepath.Join(".codex", "hooks.json"),
		"skipped " + filepath.Join(".codex", "config.toml"),
		"removed " + filepath.Join(".claude", "skills", "llm-data", "SKILL.md"),
		"removed " + openCodePluginRel,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("uninstall output does not report %q:\n%s", want, out)
		}
	}
	for _, foreign := range []string{"echo claude", "echo codex"} {
		if !strings.Contains(out, "skipped") || !strings.Contains(out, foreign) {
			t.Errorf("uninstall output does not list foreign hook %q as skipped:\n%s", foreign, out)
		}
	}
}

// Defends Codex feature ownership: setup may have enabled features.hooks, but
// uninstall cannot know that it did, so it leaves the config byte-identical and
// reports the retained setting as skipped whether or not a foreign hook remains.
func TestSetupUninstallCodexFeatureIsRetainedAndSkipped(t *testing.T) {
	for _, tc := range []struct {
		name        string
		hooksBefore string
	}{
		{name: "no foreign hook"},
		{name: "foreign hook remains", hooksBefore: `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo codex"}]}]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _ := setupEnv(t)
			if tc.hooksBefore != "" {
				writeProjectFile(t, codexHooksPath(project), tc.hooksBefore)
			}
			configBefore := "model = \"o3\" # keep this comment\n"
			writeProjectFile(t, codexConfigPath(project), configBefore)
			if _, err := runSetupCmd(t, "--path", project, "--target", "codex"); err != nil {
				t.Fatalf("setup: %v", err)
			}

			out, err := runSetupCmd(t, "--path", project, "--target", "codex", "--uninstall", "--json")
			if err != nil {
				t.Fatalf("setup --uninstall: %v", err)
			}
			configWant := "model = \"o3\" # keep this comment\n\n[features]\nhooks = true\n"
			if got := string(readFile(t, codexConfigPath(project))); got != configWant {
				t.Errorf("config.toml changed:\ngot:\n%s\nwant:\n%s", got, configWant)
			}
			var res SetupResult
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatalf("--json output is not JSON: %v\n%s", err, out)
			}
			var config *SetupFile
			for i := range res.Files {
				if res.Files[i].Path == filepath.Join(".codex", "config.toml") {
					config = &res.Files[i]
				}
			}
			if config == nil {
				t.Fatalf("uninstall result omits config.toml: %+v", res.Files)
			}
			if config.Status != "skipped" || !strings.Contains(config.Reason, "features.hooks") || !strings.Contains(config.Reason, "ownership") {
				t.Errorf("config.toml outcome = %+v, want skipped with features.hooks ownership reason", *config)
			}
		})
	}
}

// Defends truthful empty-state reporting for Codex: a config file that does
// not exist is unchanged with no ownership reason, not skipped, and the
// uninstall reports that it changed nothing.
func TestSetupUninstallMissingCodexConfigIsUnchanged(t *testing.T) {
	project, _ := setupEnv(t)
	out, err := runSetupCmd(t, "--path", project, "--target", "codex", "--uninstall", "--json")
	if err != nil {
		t.Fatalf("setup --uninstall: %v", err)
	}
	var res SetupResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, out)
	}
	if res.Changed {
		t.Errorf("uninstall with no Codex files changed=true: %+v", res.Files)
	}
	configRel := filepath.Join(".codex", "config.toml")
	for _, f := range res.Files {
		if f.Path == configRel {
			if f.Status != "unchanged" || f.Reason != "" {
				t.Errorf("absent config.toml outcome = %+v, want unchanged with no reason", f)
			}
			return
		}
	}
	t.Errorf("uninstall result omits absent config.toml: %+v", res.Files)
}

// Defends truthful uninstall planning: malformed Codex TOML is an inspection
// failure, not a confirmed unchanged file and a successful no-op.
func TestSetupUninstallRejectsMalformedCodexConfig(t *testing.T) {
	project, _ := setupEnv(t)
	config := codexConfigPath(project)
	writeProjectFile(t, config, "features = [\n")

	out, err := runSetupCmd(t, "--path", project, "--target", "codex", "--uninstall", "--json")
	if err == nil {
		t.Fatalf("malformed config.toml returned success: %s", out)
	}
	if !strings.Contains(err.Error(), "not valid TOML") || !strings.Contains(err.Error(), config) {
		t.Errorf("error does not name the malformed config and its parse failure: %v", err)
	}
	if got := string(readFile(t, config)); got != "features = [\n" {
		t.Errorf("malformed config.toml changed: %q", got)
	}
}

// Defends entry-level ownership inside a shared hook group: uninstall removes
// only setup's command, never the user's neighbouring command or its group,
// and reports changed=true for the resulting settings rewrite.
func TestSetupUninstallPreservesForeignEntriesInMixedGroup(t *testing.T) {
	project, _ := setupEnv(t)
	before := `{
  "model": "opus",
  "hooks": {
    "SessionStart": [{
      "matcher": "startup",
      "hooks": [{"type": "command", "command": "echo keep"}]
    }]
  }
}
`
	writeSettings(t, project, before)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	mixed := `{
  "model": "opus",
  "hooks": {
    "SessionStart": [{
      "matcher": "startup",
      "hooks": [
        {"type": "command", "command": "` + setupHookCommand + `"},
        {"type": "command", "command": "echo keep"}
      ]
    }]
  }
}
`
	writeSettings(t, project, mixed)
	writeProjectFile(t, skillPath(project), "foreign skill\n")
	var shape struct {
		Hooks struct {
			SessionStart []json.RawMessage `json:"SessionStart"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(mixed), &shape); err != nil {
		t.Fatal(err)
	}
	installed := sessionStartCommands(t, []byte(mixed))
	if len(shape.Hooks.SessionStart) != 1 || len(installed) != 2 || installed[0] != setupHookCommand || installed[1] != "echo keep" {
		t.Fatalf("mixed-group fixture is invalid: groups = %d, commands = %v", len(shape.Hooks.SessionStart), installed)
	}

	out, err := runSetupCmd(t, "--path", project, "--target", "claude", "--uninstall", "--json")
	if err != nil {
		t.Fatalf("setup --uninstall: %v", err)
	}
	var res SetupResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("setup --uninstall --json: %v\n%s", err, out)
	}
	if !res.Changed {
		t.Errorf("settings was rewritten but changed=false: %+v", res.Files)
	}
	assertJSONValueEqual(t, readFile(t, settingsPath(project)), []byte(before))
	settingsRel := filepath.Join(".claude", "settings.json")
	wrote, skipped := false, false
	for _, f := range res.Files {
		if f.Path != settingsRel {
			continue
		}
		wrote = wrote || f.Status == "wrote"
		skipped = skipped || (f.Status == "skipped" && f.Reason == `hook "echo keep" not written by setup`)
	}
	if !wrote || !skipped {
		t.Errorf("settings outcomes = %+v, want wrote and skipped naming the foreign command", res.Files)
	}
}

// Defends foreign-hook-only settings without a preceding setup run: uninstall
// leaves every byte alone and reports an unchanged file alongside the skipped
// foreign hook, with changed=false in TOON, JSON and plain output.
func TestSetupUninstallForeignHookOnlyChangesNothing(t *testing.T) {
	const foreignHook = "echo foreign"
	before := `{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "` + foreignHook + `"}]}]
  }
}
`
	settingsRel := filepath.Join(".claude", "settings.json")
	for _, tc := range []struct {
		name  string
		flags []string
	}{
		{name: "TOON"},
		{name: "JSON", flags: []string{"--json"}},
		{name: "plain", flags: []string{"--plain"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _ := setupEnv(t)
			writeSettings(t, project, before)
			args := []string{"setup", "--path", project, "--target", "claude", "--uninstall"}
			code, out, stderr := runCLI(t, append(args, tc.flags...)...)
			if code != 0 {
				t.Fatalf("uninstall exit %d, stderr %q:\n%s", code, stderr, out)
			}
			if got := readFile(t, settingsPath(project)); !bytes.Equal(got, []byte(before)) {
				t.Errorf("foreign-only settings changed:\ngot:\n%s\nwant:\n%s", got, before)
			}

			if tc.name == "plain" {
				for _, want := range []string{
					"unchanged " + settingsRel + "\n",
					`skipped ` + settingsRel + `: hook "` + foreignHook + `" not written by setup` + "\n",
					"nothing to do: llm-data is not set up in " + project + "\n",
				} {
					if !strings.Contains(out, want) {
						t.Errorf("plain output does not report %q:\n%s", want, out)
					}
				}
				return
			}

			var res SetupResult
			if tc.name == "JSON" {
				if err := json.Unmarshal([]byte(out), &res); err != nil {
					t.Fatalf("JSON output is invalid: %v\n%s", err, out)
				}
			} else {
				decoded, err := toon.DecodeString(out)
				if err != nil {
					t.Fatalf("TOON output is invalid: %v\n%s", err, out)
				}
				raw, err := json.Marshal(decoded)
				if err != nil {
					t.Fatalf("TOON output cannot be projected through JSON: %v\n%s", err, out)
				}
				if err := json.Unmarshal(raw, &res); err != nil {
					t.Fatalf("TOON output does not match SetupResult: %v\n%s", err, out)
				}
			}
			if res.Changed {
				t.Errorf("foreign-only settings changed=true: %+v", res.Files)
			}
			var entries []SetupFile
			for _, f := range res.Files {
				if f.Path == settingsRel {
					entries = append(entries, f)
				}
			}
			if len(entries) != 2 {
				t.Fatalf("settings entries = %+v, want unchanged and skipped", entries)
			}
			unchanged, skipped := false, false
			for _, f := range entries {
				unchanged = unchanged || (f.Status == "unchanged" && f.Reason == "")
				skipped = skipped || (f.Status == "skipped" && f.Reason == `hook "`+foreignHook+`" not written by setup`)
			}
			if !unchanged || !skipped {
				t.Errorf("settings entries = %+v, want unchanged without a reason and skipped naming %q", entries, foreignHook)
			}
		})
	}
}

// Defends deletion of a settings file only after removing setup's hook leaves
// an empty object, whether that object is {} or {"hooks":{}}. The directories
// setup created are then removed bottom-up rather than left as empty chrome.
func TestSetupUninstallDeletesEmptySettingsAndDirectories(t *testing.T) {
	for name, initial := range map[string]string{
		"empty object": "",
		"empty hooks":  `{"hooks":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			project, _ := setupEnv(t)
			if initial != "" {
				writeSettings(t, project, initial)
			}
			if _, err := runSetupCmd(t, "--path", project, "--target", "claude"); err != nil {
				t.Fatalf("setup: %v", err)
			}
			out, err := runSetupCmd(t, "--path", project, "--target", "claude", "--uninstall")
			if err != nil {
				t.Fatalf("setup --uninstall: %v", err)
			}
			if _, err := os.Stat(settingsPath(project)); !os.IsNotExist(err) {
				t.Errorf("empty settings file was retained (stat err %v)", err)
			}
			if _, err := os.Stat(filepath.Join(project, ".claude")); !os.IsNotExist(err) {
				t.Errorf("empty .claude directory was retained (stat err %v)", err)
			}
			if !strings.Contains(out, "removed "+filepath.Join(".claude", "settings.json")) {
				t.Errorf("uninstall does not report the settings deletion:\n%s", out)
			}
		})
	}
}

// Defends non-recursive directory cleanup: the managed SKILL.md is removed,
// but a user's neighbouring file keeps its directory and every parent alive,
// and the retention is explained instead of being hidden behind success.
func TestSetupUninstallRetainsNonEmptyDirectories(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	keep := filepath.Join(project, ".claude", "skills", "llm-data", "notes.txt")
	writeProjectFile(t, keep, "mine\n")

	out, err := runSetupCmd(t, "--path", project, "--target", "claude", "--uninstall")
	if err != nil {
		t.Fatalf("setup --uninstall: %v", err)
	}
	if got := string(readFile(t, keep)); got != "mine\n" {
		t.Errorf("non-recursive cleanup changed the user's file: %q", got)
	}
	if _, err := os.Stat(skillPath(project)); !os.IsNotExist(err) {
		t.Errorf("setup-owned skill was not deleted (stat err %v)", err)
	}
	if !strings.Contains(out, filepath.Join(".claude", "skills", "llm-data")) || !strings.Contains(out, "not empty") {
		t.Errorf("uninstall does not report retaining the non-empty directory:\n%s", out)
	}
}

// Defends byte ownership at deletion time: content changed after setup is no
// longer setup's to delete. Both files survive byte-for-byte and each skip
// names its reason, rather than uninstall reporting a clean removal.
func TestSetupUninstallSkipsFilesWithForeignContent(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude,opencode"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	skill := []byte("---\nname: llm-data\n---\nmy edited skill\n")
	plugin := []byte("export default { id: \"my-plugin\" };\n")
	if err := os.WriteFile(skillPath(project), skill, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(openCodePluginPath(project), plugin, 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := runSetupCmd(t, "--path", project, "--target", "claude,opencode", "--uninstall")
	if err != nil {
		t.Fatalf("setup --uninstall: %v", err)
	}
	if got := readFile(t, skillPath(project)); !bytes.Equal(got, skill) {
		t.Errorf("edited skill was changed or deleted:\n%s", got)
	}
	if got := readFile(t, openCodePluginPath(project)); !bytes.Equal(got, plugin) {
		t.Errorf("foreign OpenCode plugin was changed or deleted:\n%s", got)
	}
	for _, check := range []struct{ path, reason string }{
		{filepath.Join(".claude", "skills", "llm-data", "SKILL.md"), "differs"},
		{openCodePluginRel, "not written by setup"},
	} {
		if !strings.Contains(out, "skipped "+check.path) || !strings.Contains(out, check.reason) {
			t.Errorf("uninstall does not report skipped %s with reason %q:\n%s", check.path, check.reason, out)
		}
	}
}

// Defends uninstall idempotency across all targets: after the first cleanup a
// second run neither rewrites retained settings nor recreates managed files,
// and it explicitly says there was nothing to do.
func TestSetupUninstallSecondRunChangesNothingAndSaysSo(t *testing.T) {
	project, _ := setupEnv(t)
	writeSettings(t, project, `{"model":"opus"}`)
	writeProjectFile(t, codexConfigPath(project), "model = \"o3\" # keep\n")
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode", "--uninstall"); err != nil {
		t.Fatalf("first uninstall: %v", err)
	}
	before := snapshot(t, project)

	out, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode", "--uninstall")
	if err != nil {
		t.Fatalf("second uninstall: %v", err)
	}
	after := snapshot(t, project)
	if !reflect.DeepEqual(after, before) {
		t.Errorf("second uninstall changed files:\nbefore: %v\nafter:  %v", before, after)
	}
	if strings.Contains(out, "wrote") || strings.Contains(out, "removed") || !strings.Contains(out, "nothing to do") {
		t.Errorf("second uninstall does not report a no-op:\n%s", out)
	}
}

// Defends uninstall dry-run against partial cleanup: every planned deletion is
// reported, changed=true covers both would_write and would_remove, and all
// settings, managed files and directories stay in place.
func TestSetupUninstallDryRunRemovesNothing(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	before := snapshot(t, project)

	out, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode", "--uninstall", "--dry-run")
	if err != nil {
		t.Fatalf("setup --uninstall --dry-run: %v", err)
	}
	if after := snapshot(t, project); !reflect.DeepEqual(after, before) {
		t.Errorf("dry-run changed files:\nbefore: %v\nafter:  %v", before, after)
	}
	for _, path := range []string{settingsPath(project), skillPath(project), codexHooksPath(project), openCodePluginPath(project)} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("dry-run removed or damaged %s: %v", path, err)
		}
	}
	for _, want := range []string{
		"would remove " + filepath.Join(".claude", "settings.json"),
		"would remove " + filepath.Join(".claude", "skills", "llm-data", "SKILL.md"),
		"would remove " + filepath.Join(".codex", "hooks.json"),
		"would remove " + openCodePluginRel,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run does not report %q:\n%s", want, out)
		}
	}

	dryRunJSON := func(targets string) SetupResult {
		t.Helper()
		out, err := runSetupCmd(t, "--path", project, "--target", targets, "--uninstall", "--dry-run", "--json")
		if err != nil {
			t.Fatalf("setup --uninstall --dry-run --json: %v", err)
		}
		var res SetupResult
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("dry-run JSON output is invalid: %v\n%s", err, out)
		}
		return res
	}

	res := dryRunJSON("claude,codex,opencode")
	if !res.Changed {
		t.Errorf("dry-run has removals but changed=false: %+v", res.Files)
	}
	wouldRemove := false
	for _, f := range res.Files {
		wouldRemove = wouldRemove || (f.Path == filepath.Join(".claude", "skills", "llm-data", "SKILL.md") && f.Status == "would_remove")
	}
	if !wouldRemove {
		t.Errorf("dry-run outcomes = %+v, want skill would_remove", res.Files)
	}

	writeSettings(t, project, `{
  "model": "opus",
  "hooks": {
    "SessionStart": [{"hooks": [
      {"type": "command", "command": "`+setupHookCommand+`"},
      {"type": "command", "command": "echo keep"}
    ]}]
  }
}
`)
	writeProjectFile(t, skillPath(project), "foreign skill\n")
	before = snapshot(t, project)
	res = dryRunJSON("claude")
	if !res.Changed {
		t.Errorf("dry-run has a settings write but changed=false: %+v", res.Files)
	}
	wouldWrite := false
	for _, f := range res.Files {
		wouldWrite = wouldWrite || (f.Path == filepath.Join(".claude", "settings.json") && f.Status == "would_write")
	}
	if !wouldWrite {
		t.Errorf("dry-run outcomes = %+v, want settings would_write", res.Files)
	}
	if after := snapshot(t, project); !reflect.DeepEqual(after, before) {
		t.Errorf("dry-run with a planned write changed files:\nbefore: %v\nafter:  %v", before, after)
	}
}

// Defends planning-first cleanup: malformed JSON or nested hook shapes in a
// later target stop the command before any target's files are removed.
func TestSetupUninstallParseFailureRemovesNothing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		contents string
		wantErr  string
	}{
		{name: "invalid JSON", contents: `{"hooks": `, wantErr: "hooks.json"},
		{name: "hooks is not an object", contents: `{"hooks": 5}`, wantErr: `"hooks"`},
		{name: "SessionStart is not a list", contents: `{"hooks":{"SessionStart":{}}}`, wantErr: `"hooks.SessionStart" is not a list`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _ := setupEnv(t)
			if _, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode"); err != nil {
				t.Fatalf("setup: %v", err)
			}
			writeProjectFile(t, codexHooksPath(project), tc.contents)
			before := snapshot(t, project)

			_, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode", "--uninstall")
			if err == nil || !strings.Contains(err.Error(), "hooks.json") || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("uninstall over invalid hooks.json: err = %v, want text %q", err, tc.wantErr)
			}
			if got := output.ExitCodeFor(err); got != 1 {
				t.Errorf("ExitCodeFor = %d, want 1: %v", got, err)
			}
			if after := snapshot(t, project); !reflect.DeepEqual(after, before) {
				t.Errorf("planning failure removed or changed files:\nbefore: %v\nafter:  %v", before, after)
			}
		})
	}
}

// Defends changed=false when the very first removal fails: no file was
// removed, so every outcome is failed or not_attempted and no bytes change.
func TestSetupUninstallFirstApplyFailureChangedFalse(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	before := snapshot(t, project)
	oldRemove := setupRemove
	t.Cleanup(func() { setupRemove = oldRemove })
	setupRemove = func(path string) error {
		if path == settingsPath(project) {
			return fmt.Errorf("forced first delete failure")
		}
		return os.Remove(path)
	}

	_, err := runSetupCmd(t, "--path", project, "--uninstall", "--json")
	if err == nil || !strings.Contains(err.Error(), "forced first delete failure") {
		t.Fatalf("uninstall first delete failure: err = %v", err)
	}
	res := setupErrorResult(t, err)
	if res.Changed {
		t.Errorf("first removal failed but changed=true: %+v", res.Files)
	}
	if len(res.Files) == 0 {
		t.Fatal("failed uninstall reported no file outcomes")
	}
	for _, f := range res.Files {
		if f.Status != "failed" && f.Status != "not_attempted" {
			t.Errorf("file %s has outcome %q after the first removal failed; all files must be failed or not_attempted", f.Path, f.Status)
		}
	}
	if after := snapshot(t, project); !reflect.DeepEqual(after, before) {
		t.Errorf("first failed removal changed files:\nbefore: %v\nafter:  %v", before, after)
	}
}

// Defends apply-failure truthfulness: an earlier deletion stays removed, the
// failing deletion is failed, every later planned action is not_attempted, and
// the command error maps to exit 1 rather than reporting a clean uninstall.
func TestSetupUninstallApplyFailureReportsEveryOutcome(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	oldRemove := setupRemove
	t.Cleanup(func() { setupRemove = oldRemove })
	setupRemove = func(path string) error {
		if path == skillPath(project) {
			return fmt.Errorf("forced delete failure")
		}
		return os.Remove(path)
	}

	_, err := runSetupCmd(t, "--path", project, "--uninstall", "--json")
	if err == nil || !strings.Contains(err.Error(), "forced delete failure") {
		t.Fatalf("uninstall delete failure: err = %v", err)
	}
	if got := output.ExitCodeFor(err); got != 1 {
		t.Errorf("ExitCodeFor = %d, want 1: %v", got, err)
	}
	res := setupErrorResult(t, err)
	if !res.Changed {
		t.Errorf("settings was removed before the skill failure but changed=false: %+v", res.Files)
	}
	status := make(map[string]string, len(res.Files))
	for _, f := range res.Files {
		status[f.Path] = f.Status
	}
	settingsRel := filepath.Join(".claude", "settings.json")
	skillRel := filepath.Join(".claude", "skills", "llm-data", "SKILL.md")
	if status[settingsRel] != "removed" || status[skillRel] != "failed" {
		t.Errorf("apply outcomes = %+v, want settings removed and skill failed", res.Files)
	}
	var notAttempted bool
	for _, f := range res.Files {
		if f.Status == "not_attempted" {
			notAttempted = true
		}
	}
	if !notAttempted {
		t.Errorf("no unattempted action was reported after the failure: %+v", res.Files)
	}
	if _, statErr := os.Stat(settingsPath(project)); !os.IsNotExist(statErr) {
		t.Errorf("earlier settings deletion was not applied (stat err %v)", statErr)
	}
	if _, statErr := os.Stat(skillPath(project)); statErr != nil {
		t.Errorf("failed skill deletion did not leave the file in place: %v", statErr)
	}
}

// Defends write-failure reporting after earlier deletions: the failed settings
// rewrite is not mistaken for a removal, later targets are not attempted, and
// the machine-readable result remains pure JSON while the command exits 1.
func TestSetupUninstallApplyWriteFailureReportsEveryOutcome(t *testing.T) {
	project, _ := setupEnv(t)
	writeProjectFile(t, codexHooksPath(project), `{"notice":"keep"}`)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	oldWrite := setupWrite
	t.Cleanup(func() { setupWrite = oldWrite })
	setupWrite = func(path string, data []byte, perm os.FileMode) error {
		if path == codexHooksPath(project) {
			return fmt.Errorf("forced write failure")
		}
		return os.WriteFile(path, data, perm)
	}

	_, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode", "--uninstall", "--json")
	if err == nil || !strings.Contains(err.Error(), "forced write failure") {
		t.Fatalf("uninstall write failure: err = %v", err)
	}
	if got := output.ExitCodeFor(err); got != 1 {
		t.Errorf("ExitCodeFor = %d, want 1: %v", got, err)
	}
	res := setupErrorResult(t, err)
	status := make(map[string]string, len(res.Files))
	for _, f := range res.Files {
		status[f.Path] = f.Status
	}
	settingsRel := filepath.Join(".claude", "settings.json")
	codexHooksRel := filepath.Join(".codex", "hooks.json")
	if status[settingsRel] != "removed" || status[codexHooksRel] != "failed" || status[openCodePluginRel] != "not_attempted" {
		t.Errorf("apply outcomes = %+v, want settings removed, Codex hooks failed and OpenCode not_attempted", res.Files)
	}
	if _, statErr := os.Stat(settingsPath(project)); !os.IsNotExist(statErr) {
		t.Errorf("earlier settings deletion was not applied (stat err %v)", statErr)
	}
	if _, statErr := os.Stat(openCodePluginPath(project)); statErr != nil {
		t.Errorf("later OpenCode plugin was attempted after the write failure: %v", statErr)
	}
}

// Defends the same project-only boundary as install: uninstall in HOME must
// refuse before reading or removing user-wide agent configuration.
func TestSetupUninstallRefusesTheHomeDirectory(t *testing.T) {
	_, home := setupEnv(t)
	_, err := runSetupCmd(t, "--path", home, "--uninstall")
	if err == nil || !strings.Contains(err.Error(), "home directory") {
		t.Fatalf("uninstall in the home directory: err = %v", err)
	}
}

// Defends uninstall reads against symlink escapes: even a cleanup must not
// follow a project .claude link into an outside settings directory.
func TestSetupUninstallRefusesASymlinkOutOfTheProject(t *testing.T) {
	project, _ := setupEnv(t)
	outside := evalTemp(t)
	if err := os.Symlink(outside, filepath.Join(project, ".claude")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	_, err := runSetupCmd(t, "--path", project, "--uninstall")
	if err == nil || !strings.Contains(err.Error(), "outside the project") {
		t.Fatalf("uninstall followed a symlink out of the project: %v", err)
	}
	assertEmptyDir(t, outside)
}

// Defends the machine-readable no-op contract: a second uninstall reports
// changed=false, not merely prose that callers would have to parse.
func TestSetupUninstallSecondRunJSONChangedFalse(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := runSetupCmd(t, "--path", project, "--uninstall"); err != nil {
		t.Fatalf("first uninstall: %v", err)
	}
	out, err := runSetupCmd(t, "--path", project, "--uninstall", "--json")
	if err != nil {
		t.Fatalf("second uninstall: %v", err)
	}
	var res SetupResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("second uninstall --json: %v\n%s", err, out)
	}
	if res.Changed {
		t.Errorf("second uninstall changed=true with files %+v", res.Files)
	}
}

// Defends the owner's directory-ownership decision: an already empty directory
// has had nothing removed from it by this run, so uninstall leaves it alone even
// when its name is one setup could have created.
func TestSetupUninstallKeepsPreexistingEmptyDirectories(t *testing.T) {
	for _, tc := range []struct {
		target string
		dir    string
	}{
		{target: "claude", dir: ".claude"},
		{target: "codex", dir: ".codex"},
		{target: "opencode", dir: filepath.Join(".opencode", "plugins")},
	} {
		t.Run(tc.target, func(t *testing.T) {
			project, _ := setupEnv(t)
			dir := filepath.Join(project, tc.dir)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			out, err := runSetupCmd(t, "--path", project, "--target", tc.target, "--uninstall", "--json")
			if err != nil {
				t.Fatalf("uninstall: %v", err)
			}
			if _, err := os.Stat(dir); err != nil {
				t.Errorf("pre-existing empty directory was removed: %v", err)
			}
			var res SetupResult
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatal(err)
			}
			if res.Changed {
				t.Errorf("retaining an already empty directory reported changed=true: %+v", res.Files)
			}
			for _, file := range res.Files {
				if file.Path == tc.dir && file.Status != "skipped" {
					t.Errorf("empty directory outcome = %+v, want skipped", file)
				}
			}
		})
	}
}

// Defends actual outcomes after an apply failure: skipped foreign content,
// retained Codex configuration and an absent OpenCode plugin were never going
// to be attempted, so a later failure must not rewrite them to not_attempted.
func TestSetupUninstallFailurePreservesSkippedAndUnchanged(t *testing.T) {
	project, _ := setupEnv(t)
	if _, err := runSetupCmd(t, "--path", project, "--target", "claude,codex"); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, skillPath(project), "foreign skill\n")
	oldRemove := setupRemove
	t.Cleanup(func() { setupRemove = oldRemove })
	setupRemove = func(path string) error {
		if path == settingsPath(project) {
			return fmt.Errorf("forced first delete failure")
		}
		return os.Remove(path)
	}

	_, err := runSetupCmd(t, "--path", project, "--target", "claude,codex,opencode", "--uninstall", "--json")
	if err == nil {
		t.Fatal("forced uninstall failure returned nil")
	}
	res := setupErrorResult(t, err)
	for _, want := range []SetupFile{
		{Path: filepath.Join(".claude", "skills", "llm-data", "SKILL.md"), Status: "skipped", Reason: "differs from setupSkillContent"},
		{Path: filepath.Join(".codex", "config.toml"), Status: "skipped", Reason: "features.hooks has unknown ownership; retained"},
		{Path: openCodePluginRel, Status: "unchanged"},
	} {
		found := false
		for _, got := range res.Files {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("outcomes omit %+v after the failure: %+v", want, res.Files)
		}
	}
}

// Defends the Codex skip reason against claiming ownership of an absent key:
// an existing config without features.hooks=true is unchanged, not skipped for
// ownership of a setting it does not contain.
func TestSetupUninstallCodexConfigWithoutHooksIsUnchanged(t *testing.T) {
	project, _ := setupEnv(t)
	writeProjectFile(t, codexConfigPath(project), "model = \"o3\"\n")
	out, err := runSetupCmd(t, "--path", project, "--target", "codex", "--uninstall", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var res SetupResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	for _, file := range res.Files {
		if file.Path == filepath.Join(".codex", "config.toml") {
			if file.Status != "unchanged" || file.Reason != "" {
				t.Errorf("config outcome = %+v, want unchanged without an ownership reason", file)
			}
			return
		}
	}
	t.Fatalf("outcomes omit config.toml: %+v", res.Files)
}

// Defends setup --help describing --uninstall (epic 33). The flag list alone
// names it, so the description and examples above "Flags:" are checked on
// their own: help that only lists the flag tells a caller nothing about what
// uninstall removes, what it keeps, or that --dry-run previews it.
func TestSetupHelpDescribesUninstall(t *testing.T) {
	code, stdout, _ := runCLI(t, "setup", "--help")
	if code != 0 {
		t.Fatalf("exit %d, want 0: %q", code, stdout)
	}
	body, flags, ok := strings.Cut(stdout, "\nFlags:")
	if !ok {
		t.Fatalf("want a Flags: section in --help, got %q", stdout)
	}
	if !strings.Contains(flags, "--uninstall") {
		t.Errorf("want the flag list to name --uninstall, got %q", flags)
	}
	for _, want := range []string{
		"With --uninstall,",
		"llm-data setup --uninstall\n",
		"llm-data setup --uninstall --dry-run",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("want the help above Flags: to contain %q, got %q", want, body)
		}
	}
}
