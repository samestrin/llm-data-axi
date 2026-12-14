package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	toon "github.com/toon-format/toon-go"
)

// runRootBoth drives a fresh command tree with stdout and stderr captured
// together, so a test can see help text wherever cobra chose to write it.
func runRootBoth(t *testing.T, args ...string) string {
	t.Helper()
	root := NewRootCmd()
	restoreOutputMode(t)
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return buf.String()
}

// fakeExecutable points the home view at a known binary under a known home
// directory, so the "~" substitution is checked against a path the test
// chose rather than wherever the test binary happens to live.
func fakeExecutable(t *testing.T) (home string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	orig := executablePath
	executablePath = func() (string, error) {
		return filepath.Join(home, "go", "bin", "llm-data"), nil
	}
	t.Cleanup(func() { executablePath = orig })
	// setup sees the same fake binary: the real one is the test binary under
	// go-build, which setup refuses to register.
	stubBinary(t, false, filepath.Join(home, "go", "bin", "llm-data"))
	return home
}

// Defends AXI principle "content first": a bare `llm-data` used to print the
// whole cobra help page and exit 0, so an agent spent its first call reading a
// usage dump instead of learning what the tool is and where it is installed.
//
// Run outside any repository, so the view is bin, description and the one
// line saying there is no repository; home_test.go covers the live fields.
// Checked in --plain, the text form; the TOON default is in output_mode_test.go.
func TestRootNoArgsShowsHomeView(t *testing.T) {
	home := fakeExecutable(t)
	outsideAnyRepo(t)

	out := runRootBoth(t, "--plain")

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a bin line, a description line and a repo line, got %d lines:\n%s", len(lines), out)
	}
	if want := "bin: ~/go/bin/llm-data"; lines[0] != want {
		t.Errorf("bin line = %q, want %q", lines[0], want)
	}
	if strings.Contains(out, home) {
		t.Errorf("home directory %q printed in full instead of as ~:\n%s", home, out)
	}
	if want := "description: " + homeDescription; lines[1] != want {
		t.Errorf("description line = %q, want %q", lines[1], want)
	}
	if strings.Count(homeDescription, ". ") != 0 || !strings.HasSuffix(homeDescription, ".") {
		t.Errorf("description is not one sentence: %q", homeDescription)
	}
	for _, helpMarker := range []string{"Usage:", "Available Commands", "Flags:"} {
		if strings.Contains(out, helpMarker) {
			t.Errorf("no-argument run printed help text (%q):\n%s", helpMarker, out)
		}
	}
}

// Defends the home view reaching the structured encodings: a view that only
// existed in plain text would hand a --json or --axi caller prose it asked
// not to get.
func TestRootNoArgsHomeViewEncodings(t *testing.T) {
	fakeExecutable(t)

	var got struct {
		Bin         string `json:"bin"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(runRootBoth(t, "--json")), &got); err != nil {
		t.Fatalf("--json home view is not JSON: %v", err)
	}
	if got.Bin != "~/go/bin/llm-data" || got.Description != homeDescription {
		t.Errorf("--json home view = %+v", got)
	}

	axi := runRootBoth(t, "--axi")
	if !strings.Contains(axi, "bin: ~/go/bin/llm-data") || !strings.Contains(axi, "description: ") {
		t.Errorf("--axi home view missing bin or description:\n%s", axi)
	}
	if strings.HasPrefix(strings.TrimSpace(axi), "{") {
		t.Errorf("--axi home view is JSON, not TOON:\n%s", axi)
	}
}

// Defends --help: replacing the bare run must not take help away with it.
func TestRootHelpStillPrintsHelp(t *testing.T) {
	fakeExecutable(t)

	out := runRootBoth(t, "--help")

	for _, helpMarker := range []string{"Usage:", "Available Commands", "Flags:"} {
		if !strings.Contains(out, helpMarker) {
			t.Errorf("--help output missing %q:\n%s", helpMarker, out)
		}
	}
	if strings.Contains(out, "bin: ") {
		t.Errorf("--help printed the home view:\n%s", out)
	}
}

// Defends the root help's command list against drifting from absoluteScope:
// the helper must use the scope it is given, and the root must call it with
// absoluteScope rather than keeping a second literal list of commands.
func TestRootHelpAbsoluteScopeCannotDrift(t *testing.T) {
	const changedScope = "alpha, beta and gamma"
	got := rootLong(changedScope)
	if !strings.Contains(got, changedScope) {
		t.Fatalf("root help does not use its scope argument %q:\n%s", changedScope, got)
	}
	if strings.Contains(got, absoluteScope) {
		t.Errorf("root help kept the old scope after it changed:\n%s", got)
	}

	root := NewRootCmd()
	if want := rootLong(absoluteScope); root.Long != want {
		t.Errorf("root help is not built from absoluteScope:\ngot:\n%s\nwant:\n%s", root.Long, want)
	}
}

// Defends unknown subcommands: giving the root a Run makes cobra willing to
// treat leftover words as its arguments, which would turn a typo into a
// silent home view and exit 0. With --help as well, an Args validator on the
// root would print help and exit 0 instead.
func TestRootUnknownCommandStillFails(t *testing.T) {
	fakeExecutable(t)
	for _, args := range [][]string{{"no-such-command"}, {"no-such-command", "--help"}} {
		root := NewRootCmd()
		restoreOutputMode(t)
		root.SetOut(new(bytes.Buffer))
		root.SetErr(new(bytes.Buffer))
		root.SetArgs(args)
		err := root.Execute()
		if err == nil || !strings.Contains(err.Error(), "unknown command") {
			t.Errorf("%v: want an unknown command error, got %v", args, err)
		}
	}
}

// Defends the release-gate failure path through root, not newSetupCmd alone:
// an uninstall apply failure must be one error document carrying every file
// outcome, while a successful uninstall remains one ordinary SetupResult.
func TestRootSetupUninstallApplyFailureEmitsOneDocument(t *testing.T) {
	for _, format := range []string{"json", "toon"} {
		flag := "--json"
		if format == "toon" {
			flag = "--axi"
		}
		t.Run(format+" failure", func(t *testing.T) {
			project, _ := setupEnv(t)
			code, stdout, stderr := runCLI(t, "setup", "--path", project, flag)
			if code != 0 || stderr != "" {
				t.Fatalf("setup: exit %d, stderr %q:\n%s", code, stderr, stdout)
			}
			oldRemove := setupRemove
			t.Cleanup(func() { setupRemove = oldRemove })
			setupRemove = func(path string) error {
				if path == skillPath(project) {
					return fmt.Errorf("forced delete failure")
				}
				return os.Remove(path)
			}

			code, stdout, stderr = runCLI(t, "setup", "--path", project, "--uninstall", flag)
			if code != 1 || stderr != "" {
				t.Fatalf("failed uninstall: exit %d, stderr %q, want exit 1 and empty stderr:\n%s", code, stderr, stdout)
			}
			var got struct {
				Error   bool   `json:"error"`
				Message string `json:"message"`
				SetupResult
			}
			decodeRootDocument(t, format, stdout, &got)
			if !got.Error || !strings.Contains(got.Message, "forced delete failure") {
				t.Errorf("one error document must name the apply failure: %+v\n%s", got, stdout)
			}
			status := make(map[string]string, len(got.Files))
			for _, file := range got.Files {
				status[file.Path] = file.Status
			}
			settingsRel := filepath.Join(".claude", "settings.json")
			skillRel := filepath.Join(".claude", "skills", "llm-data", "SKILL.md")
			if status[settingsRel] != "removed" || status[skillRel] != "failed" {
				t.Errorf("file outcomes = %+v, want settings removed and skill failed", got.Files)
			}
			if !got.Changed || !got.Uninstall {
				t.Errorf("error document lost uninstall result metadata: %+v", got.SetupResult)
			}
		})

		t.Run(format+" success control", func(t *testing.T) {
			project, _ := setupEnv(t)
			if code, stdout, _ := runCLI(t, "setup", "--path", project, flag); code != 0 {
				t.Fatalf("setup: exit %d:\n%s", code, stdout)
			}
			code, stdout, stderr := runCLI(t, "setup", "--path", project, "--uninstall", flag)
			if code != 0 || stderr != "" {
				t.Fatalf("uninstall: exit %d, stderr %q:\n%s", code, stderr, stdout)
			}
			var got SetupResult
			decodeRootDocument(t, format, stdout, &got)
			if !got.Changed || !got.Uninstall || len(got.Files) == 0 {
				t.Errorf("successful SetupResult was not preserved: %+v\n%s", got, stdout)
			}
		})
	}

	project, _ := setupEnv(t)
	if code, stdout, _ := runCLI(t, "setup", "--path", project); code != 0 {
		t.Fatalf("setup: exit %d:\n%s", code, stdout)
	}
	oldRemove := setupRemove
	t.Cleanup(func() { setupRemove = oldRemove })
	setupRemove = func(path string) error {
		if path == skillPath(project) {
			return fmt.Errorf("forced delete failure")
		}
		return os.Remove(path)
	}
	code, stdout, stderr := runCLI(t, "setup", "--path", project, "--uninstall", "--plain")
	if code != 1 || stderr != "" || strings.Count(stdout, "Error:") != 1 || strings.Contains(stdout, "uninstall failed in") {
		t.Errorf("plain apply failure must emit one error, not outcomes followed by another error: exit %d, stderr %q:\n%s", code, stderr, stdout)
	}
	for _, outcome := range []string{
		"removed " + filepath.Join(".claude", "settings.json"),
		"failed " + filepath.Join(".claude", "skills", "llm-data", "SKILL.md"),
		"not attempted " + filepath.Join(".claude", "skills", "llm-data"),
	} {
		if count := strings.Count(stdout, outcome); count != 1 {
			t.Errorf("plain output must report %q exactly once, got %d:\n%s", outcome, count, stdout)
		}
	}
}

// Defends EST-12171 for --json --min: the issue asks for one document under
// --min too, where the error document's keys are err and msg, and the
// per-file outcomes must survive the minimal form.
func TestRootSetupUninstallApplyFailureEmitsOneMinDocument(t *testing.T) {
	project, _ := setupEnv(t)
	if code, stdout, _ := runCLI(t, "setup", "--path", project, "--json"); code != 0 {
		t.Fatalf("setup: exit %d:\n%s", code, stdout)
	}
	oldRemove := setupRemove
	t.Cleanup(func() { setupRemove = oldRemove })
	setupRemove = func(path string) error {
		if path == skillPath(project) {
			return fmt.Errorf("forced delete failure")
		}
		return os.Remove(path)
	}

	code, stdout, stderr := runCLI(t, "setup", "--path", project, "--uninstall", "--json", "--min")
	if code != 1 || stderr != "" {
		t.Fatalf("failed uninstall: exit %d, stderr %q, want exit 1 and empty stderr:\n%s", code, stderr, stdout)
	}
	if lines := strings.Count(strings.TrimSpace(stdout), "\n"); lines != 0 {
		t.Errorf("--min must print one line, got %d extra:\n%s", lines, stdout)
	}
	var got struct {
		Err bool   `json:"err"`
		Msg string `json:"msg"`
		SetupResult
	}
	decodeRootDocument(t, "json", stdout, &got)
	if !got.Err || !strings.Contains(got.Msg, "forced delete failure") {
		t.Errorf("one --min error document must name the apply failure: %+v\n%s", got, stdout)
	}
	status := make(map[string]string, len(got.Files))
	for _, file := range got.Files {
		status[file.Path] = file.Status
	}
	settingsRel := filepath.Join(".claude", "settings.json")
	skillRel := filepath.Join(".claude", "skills", "llm-data", "SKILL.md")
	if status[settingsRel] != "removed" || status[skillRel] != "failed" || status[".claude"] != "not_attempted" {
		t.Errorf("file outcomes = %+v, want settings removed, skill failed and .claude not_attempted", got.Files)
	}
	if !got.Changed || !got.Uninstall {
		t.Errorf("--min error document lost uninstall result metadata: %+v", got.SetupResult)
	}
}

// decodeRootDocument requires exactly one complete structured document and
// decodes it into out. json.Unmarshal alone accepts a valid first value only
// in decoder-based checks; TOON's decoder is given the whole stream.
func decodeRootDocument(t *testing.T, format, stdout string, out any) {
	t.Helper()
	raw := []byte(stdout)
	if format == "toon" {
		decoded, err := toon.DecodeString(stdout)
		if err != nil {
			t.Fatalf("stdout is not one TOON document: %v\n%s", err, stdout)
		}
		raw, err = json.Marshal(decoded)
		if err != nil {
			t.Fatalf("TOON projection: %v", err)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(out); err != nil {
		t.Fatalf("stdout is not a %s document: %v\n%s", format, err, stdout)
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		t.Fatalf("stdout contains a second %s document: %#v\n%s", format, extra, stdout)
	} else if !errors.Is(err, io.EOF) {
		t.Fatalf("stdout has trailing data after its one %s document: %v\n%s", format, err, stdout)
	}
}

// Defends the "~" substitution against a prefix that is not a path boundary:
// /home/sam must not shorten /home/samx/bin to ~x/bin.
func TestTildeHome(t *testing.T) {
	cases := []struct{ path, home, want string }{
		{"/home/sam/go/bin/llm-data", "/home/sam", "~/go/bin/llm-data"},
		{"/home/sam", "/home/sam", "~"},
		{"/home/samx/bin/llm-data", "/home/sam", "/home/samx/bin/llm-data"},
		{"/usr/local/bin/llm-data", "/home/sam", "/usr/local/bin/llm-data"},
		{"/usr/local/bin/llm-data", "", "/usr/local/bin/llm-data"},
		{"/home/sam/bin/llm-data", "/home/sam/", "~/bin/llm-data"},
	}
	for _, c := range cases {
		if got := tildeHome(c.path, c.home); got != c.want {
			t.Errorf("tildeHome(%q, %q) = %q, want %q", c.path, c.home, got, c.want)
		}
	}
}

// Defends the home view against reporting success without its content: if
// the executable path cannot be resolved, the run must fail rather than print
// an empty bin line and exit 0.
func TestRootNoArgsFailsWhenExecutableUnresolved(t *testing.T) {
	orig := executablePath
	executablePath = func() (string, error) { return "", errors.New("no /proc") }
	t.Cleanup(func() { executablePath = orig })
	root := NewRootCmd()
	restoreOutputMode(t)
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(nil)
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "cannot resolve executable path") {
		t.Errorf("want an executable path error, got %v", err)
	}
	if strings.Contains(buf.String(), "bin:") {
		t.Errorf("printed a home view despite the error:\n%s", buf.String())
	}
}

// Defends the per-invocation tree against pflag's Changed bit: PersistentPreRun
// reads Changed, so a bare run after an in-process --json run must print the
// TOON default, not JSON, and a --plain run after --axi the plain view. Both
// views are told apart by the `help` key, not by the word: `repo_root:` prints
// the checkout path, so a checkout under a directory with "help" in its name
// must not read as a help block.
func TestFreshTreeIgnoresPreviousChangedFlags(t *testing.T) {
	fakeExecutable(t)
	runRootBoth(t, "--json", "--min")

	if out := runRootBoth(t); strings.HasPrefix(strings.TrimSpace(out), "{") || !hasHelpKey(out) {
		t.Errorf("bare run after --json is not the TOON view:\n%s", out)
	}

	runRootBoth(t, "--axi", "--min")
	if out := runRootBoth(t, "--plain"); !strings.HasPrefix(out, "bin: ") || hasHelpKey(out) {
		t.Errorf("--plain run after --axi is not the plain view:\n%s", out)
	}
}

// stampVersion sets Version the way a release build's ldflags do, restoring
// the default afterwards.
func stampVersion(t *testing.T, v string) {
	t.Helper()
	orig := Version
	Version = v
	t.Cleanup(func() { Version = orig })
}

// Defends the AXI version contract: `-v` was the root --verbose that nothing
// read, `-V` was an unknown flag, and --version printed
// "llm-data version v1.0.2". Each spelling must print the bare version and a
// newline, and nothing else. release.yml stamps the tag name, so the leading
// "v" has to come off here.
func TestRootVersionSpellingsPrintBareVersion(t *testing.T) {
	fakeExecutable(t)
	for _, stamped := range []string{"v1.1.0", "1.1.0"} {
		stampVersion(t, stamped)
		for _, flag := range []string{"-v", "-V", "--version"} {
			// Through run: -V is rewritten there, before cobra parses.
			if code, out, _ := runCLI(t, flag); code != 0 || out != "1.1.0\n" {
				t.Errorf("Version=%q %s: want %q, got exit %d, %q", stamped, flag, "1.1.0\n", code, out)
			}
		}
	}
}

// Defends against a flag that is accepted and silently ignored: the root
// --verbose and --format were persistent flags no command read, so
// `grep x . --verbose` ran as if the flag were not there.
func TestRootVerboseAndFormatAreUnknownFlags(t *testing.T) {
	fakeExecutable(t)
	dir := t.TempDir()
	for _, args := range [][]string{
		{"grep", "x", dir, "--verbose"},
		{"grep", "x", dir, "--format", "json"},
		{"tree", "--path", dir, "--verbose"},
		{"--format", "json"},
	} {
		root := NewRootCmd()
		restoreOutputMode(t)
		root.SetOut(new(bytes.Buffer))
		root.SetErr(new(bytes.Buffer))
		root.SetArgs(args)
		err := root.Execute()
		if err == nil || !strings.Contains(err.Error(), "unknown flag") {
			t.Errorf("%v: want an unknown flag error, got %v", args, err)
		}
	}
}

// Defends multiexists after -v became the version: --verbose still shows
// types, and -v there is rejected by name instead of being swallowed.
func TestMultiexistsVerboseAfterVersionShorthand(t *testing.T) {
	fakeExecutable(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Without --verbose a file prints no type, so "(file)" proves the flag ran.
	out := runRootBoth(t, "multiexists", file, "--verbose", "--plain")
	if !strings.Contains(out, "(file)") {
		t.Errorf("multiexists --verbose did not show the type:\n%s", out)
	}

	root := NewRootCmd()
	restoreOutputMode(t)
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs([]string{"multiexists", file, "-v"})
	err = root.Execute()
	if err == nil || !strings.Contains(err.Error(), "unknown shorthand flag: 'v'") {
		t.Errorf("multiexists -v: want an unknown shorthand error naming 'v', got %v\n%s", err, buf.String())
	}
}
