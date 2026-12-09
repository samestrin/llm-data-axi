package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"
)

func TestGrepCommand(t *testing.T) {
	tmpDir := t.TempDir()

	// Create test files
	file1 := filepath.Join(tmpDir, "file1.txt")
	file2 := filepath.Join(tmpDir, "file2.txt")
	os.WriteFile(file1, []byte("hello world\nfoo bar"), 0644)
	os.WriteFile(file2, []byte("another line\nhello again"), 0644)

	tests := []struct {
		name     string
		args     []string
		expected []string
		hasError bool
	}{
		{
			name:     "basic grep",
			args:     []string{"hello", file1},
			expected: []string{"hello world"},
		},
		{
			name:     "grep with line numbers",
			args:     []string{"hello", file1, "-n"},
			expected: []string{"1:"},
		},
		{
			name:     "case insensitive",
			args:     []string{"HELLO", file1, "-i"},
			expected: []string{"hello world"},
		},
		{
			name:     "files only mode",
			args:     []string{"hello", tmpDir, "-l"},
			expected: []string{"file1.txt", "file2.txt"},
		},
		{
			name:     "no matches",
			args:     []string{"nonexistent", file1},
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newGrepCmd()
			buf := new(bytes.Buffer)
			errBuf := new(bytes.Buffer)
			cmd.SetOut(buf)
			cmd.SetErr(errBuf)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()

			if tt.hasError {
				if err == nil {
					t.Errorf("expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			output := buf.String()
			for _, exp := range tt.expected {
				if !strings.Contains(output, exp) {
					t.Errorf("output %q should contain %q", output, exp)
				}
			}
		})
	}
}

// TestGrepJSONOutput tests JSON output mode
func TestGrepJSONOutput(t *testing.T) {
	tmpDir := t.TempDir()
	file := filepath.Join(tmpDir, "test.txt")
	os.WriteFile(file, []byte("hello world\nfoo bar"), 0644)

	cmd := newGrepCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"hello", file, "--json"})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	// JSON output should have proper structure
	if !strings.Contains(output, "{") {
		t.Errorf("JSON output should contain JSON structure, got: %s", output)
	}
}

// TestGrepMinimalOutput tests minimal output mode
func TestGrepMinimalOutput(t *testing.T) {
	tmpDir := t.TempDir()
	file := filepath.Join(tmpDir, "test.txt")
	os.WriteFile(file, []byte("hello world\nfoo bar"), 0644)

	cmd := newGrepCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"hello", file, "--min"})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	// Minimal output should contain the match
	if !strings.Contains(output, "hello") {
		t.Errorf("minimal output should contain 'hello', got: %s", output)
	}
}

// TestGrepDirectory tests grepping in a directory
func TestGrepDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "subdir")
	os.MkdirAll(subDir, 0755)

	os.WriteFile(filepath.Join(tmpDir, "root.txt"), []byte("root hello"), 0644)
	os.WriteFile(filepath.Join(subDir, "sub.txt"), []byte("sub hello"), 0644)

	cmd := newGrepCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"hello", tmpDir})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	// Should find matches in both files
	if !strings.Contains(output, "root") || !strings.Contains(output, "sub") {
		t.Errorf("should find matches in both files, got: %s", output)
	}
}

// TestGrepInvalidPattern tests error handling for invalid regex
func TestGrepInvalidPattern(t *testing.T) {
	tmpDir := t.TempDir()
	file := filepath.Join(tmpDir, "test.txt")
	os.WriteFile(file, []byte("hello world"), 0644)

	cmd := newGrepCmd()
	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(errBuf)
	cmd.SetArgs([]string{"[invalid", file})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for invalid regex pattern")
	}
}

// grepCLIArgsEnv carries the CLI arguments to TestGrepCLIHelperProcess, one per
// line. When it is unset the helper does nothing.
const grepCLIArgsEnv = "LLM_DATA_GREP_CLI_ARGS"

// TestGrepCLIHelperProcess is not a test on its own. runGrepCLI re-executes the
// test binary into it so that Execute runs exactly as the shipped binary does,
// including os.Exit, and the process status can be observed.
func TestGrepCLIHelperProcess(t *testing.T) {
	raw, ok := os.LookupEnv(grepCLIArgsEnv)
	if !ok {
		return
	}
	os.Args = append([]string{"llm-data"}, strings.Split(raw, "\n")...)
	Execute()
	os.Exit(0)
}

// runGrepCLI runs llm-data with args in a child process and returns its stdout,
// its stderr and its exit code.
func runGrepCLI(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestGrepCLIHelperProcess$")
	c.Env = append(os.Environ(), grepCLIArgsEnv+"="+strings.Join(args, "\n"))
	stdout := new(bytes.Buffer)
	c.Stdout = stdout
	stderr := new(bytes.Buffer)
	c.Stderr = stderr
	err := c.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("run %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), c.ProcessState.ExitCode()
}

// TestGrepMissingPathFailsInEveryMode defends against grep skipping a path that
// does not exist. It used to `continue` past the failed os.Stat, so
// `grep foo /nonexistent --axi` printed `pattern: foo` and exited 0: a wrong
// path read exactly like a search that found nothing.
func TestGrepMissingPathFailsInEveryMode(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	// Every mode writes the error to stdout, so a consumer reads one stream.
	modes := []struct {
		name string
		flag []string
	}{
		{"plain", []string{"--plain"}},
		{"json", []string{"--json"}},
		{"axi", []string{"--axi"}},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			args := append([]string{"grep", "foo", missing}, m.flag...)
			stdout, stderr, code := runGrepCLI(t, args...)
			if code == 0 {
				t.Errorf("exit 0 for a missing path; stdout:\n%s", stdout)
			}
			if !strings.Contains(stdout, "path not found") || !strings.Contains(stdout, missing) {
				t.Errorf("error does not name the missing path:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
			}
			if strings.Contains(stdout, "pattern: foo") || strings.Contains(stdout, `"pattern": "foo"`) {
				t.Errorf("printed a result as if the search ran:\n%s", stdout)
			}
		})
	}
}

// TestGrepMissingPathAmongRealOnesFails defends against a missing path being
// hidden by a real one beside it: matches from the real file must not make the
// run look complete when one of the paths it was asked to search was never read.
func TestGrepMissingPathAmongRealOnesFails(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.txt")
	if err := os.WriteFile(real, []byte("foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := newGrepCmd()
	cmd.SetOut(new(bytes.Buffer))
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs([]string{"foo", real, filepath.Join(dir, "gone")})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "path not found") {
		t.Fatalf("err = %v, want path not found", err)
	}
}

// TestGrepUnreadablePathFails defends the other os.Stat failure: a path that
// exists in name but cannot be statted (here, a regular file used as a
// directory) must fail too, not be skipped.
func TestGrepUnreadablePathFails(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := newGrepCmd()
	cmd.SetOut(new(bytes.Buffer))
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs([]string{"foo", filepath.Join(file, "child")})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected an error for a path under a regular file")
	}
}

// TestGrepTruncatesLongLinesWithHint defends AXI principle 3 for grep: a
// matching line used to be emitted whole in every mode, so one long line could
// cost hundreds of tokens with no way to tell it was partial. The default now
// cuts the line at a limit and says so (a truncated flag, the full length, a
// next step); --full opts out.
func TestGrepTruncatesLongLinesWithHint(t *testing.T) {
	dir := t.TempDir()
	longLine := "needle" + strings.Repeat("x", 400)
	file := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(file, []byte(longLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"--json", "--axi"} {
		t.Run(mode, func(t *testing.T) {
			stdout, _, code := runGrepCLI(t, "grep", "needle", file, mode)
			if code != 0 {
				t.Fatalf("exit %d; stdout:\n%s", code, stdout)
			}
			if !strings.Contains(stdout, "truncated") {
				t.Errorf("a cut line did not say it was truncated:\n%s", stdout)
			}
			if !strings.Contains(stdout, "full_length") {
				t.Errorf("no size hint for the cut line:\n%s", stdout)
			}
			if !strings.Contains(stdout, "full") || !strings.Contains(stdout, "--full") {
				t.Errorf("no --full next step offered:\n%s", stdout)
			}
			if strings.Count(stdout, "x") > 220 {
				t.Errorf("the line was emitted nearly whole (%d x's):\n%s",
					strings.Count(stdout, "x"), truncForMsg(stdout))
			}
		})
	}

	t.Run("plain", func(t *testing.T) {
		stdout, _, code := runGrepCLI(t, "grep", "needle", file, "--plain")
		if code != 0 {
			t.Fatalf("exit %d", code)
		}
		if !strings.Contains(stdout, "...") {
			t.Errorf("a cut plain line has no ellipsis marker:\n%s", truncForMsg(stdout))
		}
	})

	t.Run("full", func(t *testing.T) {
		stdout, _, code := runGrepCLI(t, "grep", "needle", file, "--json", "--full")
		if code != 0 {
			t.Fatalf("exit %d; stdout:\n%s", code, stdout)
		}
		var res struct {
			Matches []struct {
				Text      string `json:"text"`
				Truncated bool   `json:"truncated"`
			} `json:"matches"`
		}
		if err := json.Unmarshal([]byte(stdout), &res); err != nil {
			t.Fatalf("parse: %v\n%s", err, stdout)
		}
		if len(res.Matches) != 1 || len(res.Matches[0].Text) != len(longLine) {
			t.Errorf("--full did not return the whole line: got %d bytes, want %d",
				len(res.Matches[0].Text), len(longLine))
		}
		if res.Matches[0].Truncated {
			t.Error("--full still reported the line as truncated")
		}
	})
}

// TestGrepExplicitZeroTotal defends AXI principles 4 and 5 for grep: a search
// with no matches used to print nothing at all in plain mode and carry no
// count in any mode, so "no matches" and "something went wrong" read the same.
// Every mode must now state the zero.
func TestGrepExplicitZeroTotal(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(file, []byte("foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, _, code := runGrepCLI(t, "grep", "zzq", file, "--json")
	if code != 0 {
		t.Fatalf("exit %d; stdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, `"total_matches": 0`) {
		t.Errorf("--json dropped the zero total:\n%s", stdout)
	}

	stdout, _, code = runGrepCLI(t, "grep", "zzq", file, "--axi")
	if code != 0 {
		t.Fatalf("exit %d; stdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "total_matches: 0") {
		t.Errorf("--axi dropped the zero total:\n%s", stdout)
	}

	stdout, _, code = runGrepCLI(t, "grep", "zzq", file, "--plain")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stdout, "total: 0") {
		t.Errorf("plain mode said nothing about zero matches:\n%q", stdout)
	}
}

// TestGrepStatesEmptyList defends VISION.md's "A command that returns a list
// always returns the key, even when the list is empty": a zero-match grep
// dropped matches (and files under -l) through omitempty, so "searched, found
// nothing" and "field not reported" read the same in TOON and --json. The key
// must carry an empty list, not null: a nil slice marshals to null, which is
// still not a list.
func TestGrepStatesEmptyList(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(file, []byte("foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// checkEmptyLists asserts both list keys are present as empty lists. A
	// missing key and a null both unmarshal to a nil slice; only [] gives a
	// non-nil slice of length zero.
	checkEmptyLists := func(t *testing.T, stdout string) {
		t.Helper()
		var res struct {
			Matches []GrepMatch `json:"matches"`
			Files   []string    `json:"files"`
		}
		if err := json.Unmarshal([]byte(stdout), &res); err != nil {
			t.Fatalf("parse: %v\n%s", err, stdout)
		}
		if res.Matches == nil || len(res.Matches) != 0 {
			t.Errorf("matches is absent or null, want an empty list:\n%s", stdout)
		}
		if res.Files == nil || len(res.Files) != 0 {
			t.Errorf("files is absent or null, want an empty list:\n%s", stdout)
		}
	}

	t.Run("json zero matches", func(t *testing.T) {
		stdout, _, code := runGrepCLI(t, "grep", "zzq", file, "--json")
		if code != 0 {
			t.Fatalf("exit %d; stdout:\n%s", code, stdout)
		}
		checkEmptyLists(t, stdout)
	})

	t.Run("toon zero matches", func(t *testing.T) {
		stdout, _, code := runGrepCLI(t, "grep", "zzq", file, "--axi")
		if code != 0 {
			t.Fatalf("exit %d; stdout:\n%s", code, stdout)
		}
		// TOON spells an empty list as key[0]: — the header with a zero row
		// count. A dropped key has no header; a nil slice prints null.
		for _, want := range []string{"matches[0]:", "files[0]:"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("TOON lacks the empty list %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("json -l zero matches", func(t *testing.T) {
		stdout, _, code := runGrepCLI(t, "grep", "zzq", file, "-l", "--json")
		if code != 0 {
			t.Fatalf("exit %d; stdout:\n%s", code, stdout)
		}
		checkEmptyLists(t, stdout)
	})

	t.Run("toon -l zero matches", func(t *testing.T) {
		stdout, _, code := runGrepCLI(t, "grep", "zzq", file, "-l", "--axi")
		if code != 0 {
			t.Fatalf("exit %d; stdout:\n%s", code, stdout)
		}
		if !strings.Contains(stdout, "files[0]:") {
			t.Errorf("TOON -l lacks the empty files list:\n%s", stdout)
		}
	})

	// The non-zero side must not move: one match still carries its file and
	// text, and -l still names the one file with a match.
	t.Run("one match unchanged", func(t *testing.T) {
		hit := filepath.Join(dir, "hit.txt")
		if err := os.WriteFile(hit, []byte("needle\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		stdout, _, code := runGrepCLI(t, "grep", "needle", hit, "--json")
		if code != 0 {
			t.Fatalf("exit %d; stdout:\n%s", code, stdout)
		}
		var res struct {
			Matches      []GrepMatch `json:"matches"`
			TotalMatches int         `json:"total_matches"`
		}
		if err := json.Unmarshal([]byte(stdout), &res); err != nil {
			t.Fatalf("parse: %v\n%s", err, stdout)
		}
		if len(res.Matches) != 1 || res.Matches[0].Text != "needle" || res.TotalMatches != 1 {
			t.Errorf("one-match run changed: %+v\n%s", res, stdout)
		}

		stdout, _, code = runGrepCLI(t, "grep", "needle", hit, "-l", "--json")
		if code != 0 {
			t.Fatalf("exit %d; stdout:\n%s", code, stdout)
		}
		var lres struct {
			Files        []string `json:"files"`
			TotalMatches int      `json:"total_matches"`
		}
		if err := json.Unmarshal([]byte(stdout), &lres); err != nil {
			t.Fatalf("parse: %v\n%s", err, stdout)
		}
		if len(lres.Files) != 1 || lres.TotalMatches != 1 {
			t.Errorf("-l one-match run changed: %+v\n%s", lres, stdout)
		}
	})
}

// TestGrepCountsMatches defends the non-zero side of principle 4: the total
// must be the number of matching lines (or files, with -l), not a field that
// only appears when it is non-zero.
func TestGrepCountsMatches(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("needle\nneedle again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("nothing here\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, _, code := runGrepCLI(t, "grep", "needle", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d; stdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, `"total_matches": 2`) {
		t.Errorf("wrong or missing total:\n%s", stdout)
	}

	stdout, _, code = runGrepCLI(t, "grep", "needle", dir, "-l", "--json")
	if code != 0 {
		t.Fatalf("exit %d; stdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, `"total_matches": 1`) {
		t.Errorf("-l must count files with matches, not lines:\n%s", stdout)
	}
}

// truncForMsg keeps a failure message readable when the payload is one huge
// line: the point of the assertion is the shape, not 400 bytes of 'x'.
func truncForMsg(s string) string {
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}

// TestGrepTruncationKeepsUTF8Valid defends the 200-byte cut against splitting
// a multi-byte rune: truncate sliced at a raw byte index, so a line whose
// 200th byte fell inside "é" emitted half a rune, which --json turned into
// U+FFFD and --axi wrote out as invalid UTF-8.
func TestGrepTruncationKeepsUTF8Valid(t *testing.T) {
	dir := t.TempDir()
	// 199 ASCII bytes, then 2-byte runes: the first "é" spans bytes 199-200.
	longLine := "needle" + strings.Repeat("x", 193) + strings.Repeat("é", 50)
	file := filepath.Join(dir, "utf8.txt")
	if err := os.WriteFile(file, []byte(longLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, _, code := runGrepCLI(t, "grep", "needle", file, "--json")
	if code != 0 {
		t.Fatalf("exit %d; stdout:\n%s", code, stdout)
	}
	var res struct {
		Matches []struct {
			Text       string `json:"text"`
			FullLength int    `json:"full_length"`
		} `json:"matches"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("parse: %v\n%s", err, stdout)
	}
	if len(res.Matches) != 1 {
		t.Fatalf("expected one match:\n%s", stdout)
	}
	text := res.Matches[0].Text
	if !utf8.ValidString(text) || strings.ContainsRune(text, utf8.RuneError) {
		t.Errorf("cut split a rune: %q", text)
	}
	if !strings.HasSuffix(text, "...") {
		t.Errorf("cut line lost its ... marker: %q", text)
	}
	if res.Matches[0].FullLength != len(longLine) {
		t.Errorf("full_length = %d, want %d", res.Matches[0].FullLength, len(longLine))
	}

	stdout, _, code = runGrepCLI(t, "grep", "needle", file, "--axi")
	if code != 0 {
		t.Fatalf("exit %d; stdout:\n%s", code, stdout)
	}
	if !utf8.ValidString(stdout) {
		t.Errorf("--axi emitted invalid UTF-8:\n%q", stdout)
	}
}

// TestTruncateCutsOnRuneBoundary defends truncate itself: the cut must land
// on a rune start at or below maxLen, never inside a multi-byte rune.
func TestTruncateCutsOnRuneBoundary(t *testing.T) {
	for _, tt := range []struct {
		in   string
		max  int
		want string
	}{
		{"abcé", 4, "abc..."},     // "é" is bytes 3-4: the cut at 4 splits it
		{"abcéd", 5, "abcé..."},   // the cut falls after "é"
		{"日本語", 4, "日..."},        // 3-byte runes: back off to byte 3
		{"short", 10, "short"},    // under the limit: untouched
		{"exactly", 7, "exactly"}, // at the limit: untouched
	} {
		got := truncate(tt.in, tt.max)
		if got != tt.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("truncate(%q, %d) = %q is not valid UTF-8", tt.in, tt.max, got)
		}
	}
}

// TestTruncateNoRuneStartBeforeCut defends the back-off loop's stop at 0: a
// line whose bytes up to the cut are all UTF-8 continuation bytes (Latin-1 or
// binary content) has no rune start to back off to, and an unbounded loop
// indexed s[-1] and panicked. Such a line yields just the marker.
func TestTruncateNoRuneStartBeforeCut(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("truncate panicked on continuation-only bytes: %v", r)
		}
	}()
	got := truncate(strings.Repeat("\x80", 300), 200)
	if got != "..." {
		t.Errorf("truncate = %q, want %q", got, "...")
	}
	if !utf8.ValidString(got) {
		t.Errorf("truncate = %q is not valid UTF-8", got)
	}
}

// TestGrepPlainModePrintsFullHint defends plain mode's next step: the --full
// hint went into Help, which printGrepText never printed, so a cut line ended
// in a bare "..." that read like content with no way to learn about --full.
// The hint must appear when a line was cut and not when none was.
func TestGrepPlainModePrintsFullHint(t *testing.T) {
	dir := t.TempDir()
	long := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(long, []byte("needle"+strings.Repeat("x", 400)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	short := filepath.Join(dir, "short.txt")
	if err := os.WriteFile(short, []byte("needle here\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, _, code := runGrepCLI(t, "grep", "needle", long, "--plain")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stdout, "--full") {
		t.Errorf("a cut plain line gave no --full hint:\n%s", truncForMsg(stdout))
	}

	stdout, _, code = runGrepCLI(t, "grep", "needle", short, "--plain")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(stdout, "--full") {
		t.Errorf("printed the --full hint with nothing cut:\n%s", stdout)
	}
}

// TestGrepFindsMatchesOnLinesOver64KiB defends grep against a false zero on
// minified or generated files: bufio.Scanner stops at a line over its 64 KiB
// token limit, and scanner.Err() was never checked, so `grep needle min.js
// --full` printed `total: 0` and exited 0 with a real match in the file. A
// line past that size, and every line after it, must still be searched.
func TestGrepFindsMatchesOnLinesOver64KiB(t *testing.T) {
	longLine := "needle" + strings.Repeat("x", 100*1024)
	file := filepath.Join(t.TempDir(), "min.js")
	if err := os.WriteFile(file, []byte(longLine+"\nneedle after\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := runGrepCLI(t, "grep", "needle", file, "--json", "--full")
	if code != 0 {
		t.Fatalf("exit %d; stderr:\n%s", code, stderr)
	}
	var res struct {
		Matches []struct {
			Text string `json:"text"`
		} `json:"matches"`
		TotalMatches int `json:"total_matches"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("parse: %v\n%s", err, truncForMsg(stdout))
	}
	if res.TotalMatches != 2 || len(res.Matches) != 2 {
		t.Fatalf("total_matches = %d with %d matches, want 2 and 2:\n%s",
			res.TotalMatches, len(res.Matches), truncForMsg(stdout))
	}
	if res.Matches[0].Text != longLine {
		t.Errorf("--full did not return the whole %d-byte line: got %d bytes",
			len(longLine), len(res.Matches[0].Text))
	}
	if res.Matches[1].Text != "needle after" {
		t.Errorf("line after the long one = %q, want %q", res.Matches[1].Text, "needle after")
	}

	stdout, _, code = runGrepCLI(t, "grep", "needle", file, "--plain")
	if code != 0 || !strings.Contains(stdout, "total: 2") {
		t.Errorf("plain mode: exit %d, want total: 2:\n%s", code, truncForMsg(stdout))
	}
}

// TestGrepLinesKeepScannerLineEndings defends the line reader that replaced
// bufio.Scanner: a CRLF file's lines must not carry the \r, and a last line
// with no newline must still be read, exactly as before.
func TestGrepLinesKeepScannerLineEndings(t *testing.T) {
	var got []string
	err := grepLines(strings.NewReader("one\r\ntwo\nthree"), func(line string) bool {
		got = append(got, line)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"one", "two", "three"}; !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// TestGrepLinesReportsReadErrors defends against a failed read ending the
// scan quietly: a read error must reach the caller, not look like the end of
// a file with no more matches.
func TestGrepLinesReportsReadErrors(t *testing.T) {
	boom := errors.New("boom")
	r := io.MultiReader(strings.NewReader("needle\n"), iotest.ErrReader(boom))
	n := 0
	err := grepLines(r, func(string) bool { n++; return true })
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
	if n != 1 {
		t.Errorf("read %d lines before the error, want 1", n)
	}
}

// TestGrepSkipsDirectorySymlinksInTree defends grep over an ordinary tree that
// holds a symlink to a directory (pnpm, vendor and venv layouts do).
// filepath.Walk reports such a link as a file, so grep opened it and the first
// read returned EISDIR; once read errors were reported instead of dropped,
// that failed the whole search and hid the real matches. The link is not a
// file to search, so it is skipped and the run returns its matches.
func TestGrepSkipsDirectorySymlinksInTree(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "target"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "a.txt"), []byte("needle here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(dir, "link")); err != nil {
		t.Skipf("cannot create a symlink here: %v", err)
	}

	for _, mode := range [][]string{{"--json"}, {"--plain"}} {
		stdout, stderr, code := runGrepCLI(t, append([]string{"grep", "needle", dir}, mode...)...)
		if code != 0 {
			t.Fatalf("%v: exit %d; stdout:\n%s\nstderr:\n%s", mode, code, stdout, stderr)
		}
		if !strings.Contains(stdout, "needle here") {
			t.Errorf("%v: the match beside the directory symlink was lost:\n%s", mode, stdout)
		}
	}
}

// TestGrepReadErrorUsesShownPath defends the read error's path against the
// successful output/--absolute split: callers must see the same spelling in
// both places, rather than an absolute path only when something goes wrong.
func TestGrepReadErrorUsesShownPath(t *testing.T) {
	dir := realTempDir(t)
	t.Chdir(dir)
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	orig := grepOpen
	t.Cleanup(func() { grepOpen = orig })
	grepOpen = func(string) (io.ReadCloser, error) {
		return io.NopCloser(io.MultiReader(
			strings.NewReader("needle\n"), iotest.ErrReader(errors.New("boom")))), nil
	}

	for _, tc := range []struct {
		name  string
		flags []string
		want  string
	}{
		{name: "relative", want: "read a.txt: boom"},
		{name: "absolute", flags: []string{"--absolute"}, want: "read " + file + ": boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"grep", "needle", "a.txt", "--plain"}, tc.flags...)
			code, stdout, _ := runCLI(t, args...)
			if code == 0 {
				t.Fatalf("a failed read reported success: %s", stdout)
			}
			if !strings.Contains(stdout, tc.want) {
				t.Errorf("error must name %q; output: %s", tc.want, stdout)
			}
		})
	}
}

// TestGrepReadErrorFailsTheRun defends the read-error path in runGrep: a file
// whose read fails part-way must fail the run and name the file once, not end
// the scan quietly as if the file had no more matches.
func TestGrepReadErrorFailsTheRun(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, []byte("needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := grepOpen
	t.Cleanup(func() { grepOpen = orig })

	// A bare error gets the file named; an *os.PathError, which is what
	// os.File.Read returns, already names it and must not be wrapped twice.
	for _, readErr := range []error{
		errors.New("boom"),
		&os.PathError{Op: "read", Path: file, Err: errors.New("boom")},
	} {
		grepOpen = func(string) (io.ReadCloser, error) {
			return io.NopCloser(io.MultiReader(strings.NewReader("needle\n"), iotest.ErrReader(readErr))), nil
		}

		cmd := newGrepCmd()
		out := new(bytes.Buffer)
		cmd.SetOut(out)
		cmd.SetErr(new(bytes.Buffer))
		cmd.SetArgs([]string{"needle", file})
		err := cmd.Execute()
		if err == nil {
			t.Fatalf("a failed read reported success:\n%s", out.String())
		}
		if msg := err.Error(); strings.Count(msg, file) != 1 || !strings.Contains(msg, "boom") {
			t.Errorf("err = %q, want it to name %s once and carry the cause", msg, file)
		}
		if strings.Contains(out.String(), "total") {
			t.Errorf("printed a result for a failed search:\n%s", out.String())
		}
	}
}

// TestGrepLinesCapsLineLength defends against the OOM kill a newline-less file
// caused: `llm-data grep x /proc/self/pagemap` read one unbounded line until
// the kernel killed the process. A line over the cap must be an error naming
// the line, read no further than the cap, and never reach fn.
func TestGrepLinesCapsLineLength(t *testing.T) {
	orig := grepMaxLineBytes
	t.Cleanup(func() { grepMaxLineBytes = orig })
	grepMaxLineBytes = 100 << 10

	// A line exactly at the cap is still read whole, as is the line after it.
	atCap := strings.Repeat("x", grepMaxLineBytes)
	var got []string
	err := grepLines(strings.NewReader(atCap+"\nnext\n"), func(line string) bool {
		got = append(got, line)
		return true
	})
	if err != nil {
		t.Fatalf("a line at the cap failed: %v", err)
	}
	if want := []string{atCap, "next"}; !slices.Equal(got, want) {
		t.Errorf("read %d lines, want the line at the cap and the one after it", len(got))
	}

	// An endless line stops at the cap instead of growing without bound.
	endless := &countingReader{r: iotest.OneByteReader(neverNewline{})}
	calls := 0
	err = grepLines(io.MultiReader(strings.NewReader("ok\n"), endless), func(string) bool { calls++; return true })
	if !errors.Is(err, errLineTooLong) {
		t.Fatalf("err = %v, want errLineTooLong", err)
	}
	if !strings.Contains(err.Error(), "line 2") {
		t.Errorf("err = %q, want it to name line 2", err)
	}
	if calls != 1 {
		t.Errorf("fn called %d times, want 1: the over-long line must not reach it", calls)
	}
	if endless.n > 2*grepMaxLineBytes {
		t.Errorf("read %d bytes of the endless line, want no more than about the %d-byte cap", endless.n, grepMaxLineBytes)
	}
}

// neverNewline is a file with no end and no newline, like /proc/self/pagemap.
type neverNewline struct{}

func (neverNewline) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// TestGrepOverLongLineFailsNamingTheFile defends the caller's side of the cap:
// a file with a line over it must fail the run with an error that names the
// file and the limit, never print a result that reads as "no match".
func TestGrepOverLongLineFailsNamingTheFile(t *testing.T) {
	orig := grepMaxLineBytes
	t.Cleanup(func() { grepMaxLineBytes = orig })
	grepMaxLineBytes = 1024

	file := filepath.Join(t.TempDir(), "huge.txt")
	if err := os.WriteFile(file, []byte(strings.Repeat("x", 4096)+"\nneedle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := newGrepCmd()
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs([]string{"needle", file})
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("an over-long line reported success:\n%s", out.String())
	}
	if msg := err.Error(); !strings.Contains(msg, file) || !strings.Contains(msg, "1024") {
		t.Errorf("err = %q, want it to name %s and the 1024-byte limit", msg, file)
	}
	if strings.Contains(out.String(), "total") {
		t.Errorf("printed a result for a failed search:\n%s", out.String())
	}
}

// TestGrepSkipsBinaryFilesAndSaysSo defends two things. A binary file (a NUL
// byte in its first 8000 bytes, the test git and GNU grep use) is not searched
// line by line: /proc/self/pagemap is one, and reading it as text is what ran
// the process out of memory. And the skip is stated in every mode, because a
// silently skipped file is a "total: 0" that hides a file never searched.
func TestGrepSkipsBinaryFilesAndSaysSo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("needle in text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.bin"), []byte("needle\x00\x01\x02\nneedle\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := runGrepCLI(t, "grep", "needle", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d; stderr:\n%s", code, stderr)
	}
	var res struct {
		Matches []struct {
			File string `json:"file"`
		} `json:"matches"`
		BinarySkipped []string `json:"binary_skipped"`
		TotalMatches  int      `json:"total_matches"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("parse: %v\n%s", err, stdout)
	}
	if res.TotalMatches != 1 || len(res.Matches) != 1 || filepath.Base(res.Matches[0].File) != "a.txt" {
		t.Errorf("want the one text match only, got:\n%s", stdout)
	}
	if len(res.BinarySkipped) != 1 || filepath.Base(res.BinarySkipped[0]) != "b.bin" {
		t.Errorf("binary_skipped = %q, want [b.bin]", res.BinarySkipped)
	}

	stdout, _, code = runGrepCLI(t, "grep", "needle", filepath.Join(dir, "b.bin"), "--plain")
	if code != 0 {
		t.Fatalf("plain mode: exit %d", code)
	}
	if !strings.Contains(stdout, "binary skipped: "+filepath.Join(dir, "b.bin")) || !strings.Contains(stdout, "total: 0") {
		t.Errorf("plain mode must name the skipped binary file beside total: 0:\n%s", stdout)
	}
}

// TestGrepPlainModeCapsBinarySkippedLines defends plain output in a tree with
// many binary files (checked-in images): one line per skipped file would bury
// the matches. Plain mode names the first few and counts the rest; --json
// keeps every name.
func TestGrepPlainModeCapsBinarySkippedLines(t *testing.T) {
	dir := t.TempDir()
	for i := range 8 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("img%d.png", i)), []byte("\x89PNG\x00"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	stdout, _, code := runGrepCLI(t, "grep", "needle", dir, "--plain")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if n := strings.Count(stdout, "binary skipped: "+dir); n != grepBinarySkippedShown {
		t.Errorf("plain mode named %d skipped files, want %d:\n%s", n, grepBinarySkippedShown, stdout)
	}
	if !strings.Contains(stdout, fmt.Sprintf("binary skipped: %d more", 8-grepBinarySkippedShown)) {
		t.Errorf("plain mode must count the files it did not name:\n%s", stdout)
	}

	stdout, _, _ = runGrepCLI(t, "grep", "needle", dir, "--json")
	var res struct {
		BinarySkipped []string `json:"binary_skipped"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil || len(res.BinarySkipped) != 8 {
		t.Errorf("--json must name all 8 skipped files, got %d (%v)", len(res.BinarySkipped), err)
	}
}

// unreadableGitignoreDir returns a directory whose .gitignore exists but
// cannot be read, beside a.txt holding "needle", and the .gitignore's path.
func unreadableGitignoreDir(t *testing.T) (dir, gitignorePath string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitignorePath = filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte("*.log\n"), 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(gitignorePath, 0644) })
	if _, err := os.ReadFile(gitignorePath); err == nil {
		t.Skip("running as a user that reads mode-000 files")
	}
	return dir, gitignorePath
}

// assertGitignoreError checks a run failed with exit 1 and a JSON error naming
// the unreadable .gitignore, and reported nothing as a result.
func assertGitignoreError(t *testing.T, code int, stdout, gitignorePath string) {
	t.Helper()
	if code != 1 {
		t.Errorf("exit %d, want 1: %s", code, stdout)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	if got["error"] != true {
		t.Errorf("want error: true, got %s", stdout)
	}
	msg, _ := got["message"].(string)
	if !strings.Contains(msg, gitignorePath) {
		t.Errorf("message must name %s, got %s", gitignorePath, stdout)
	}
	if strings.Contains(stdout, "a.txt") {
		t.Errorf("a failed run must not report files as a result: %s", stdout)
	}
}

// Defends grep against discarding NewParser's error: an unreadable .gitignore
// became an empty matcher, so nothing was ignored and the search exited 0.
func TestGrepUnreadableGitignoreIsAnError(t *testing.T) {
	dir, gitignorePath := unreadableGitignoreDir(t)
	code, stdout, _ := runCLI(t, "grep", "needle", dir, "--json")
	assertGitignoreError(t, code, stdout, gitignorePath)
}
