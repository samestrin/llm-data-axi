package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// argsFixture is a directory holding one markdown file with two list
// checkboxes and one heading checkbox, one two-line text file, and two empty
// numbered files for highest, so each count mode and each --style gives a
// different number.
func argsFixture(t *testing.T) string {
	t.Helper()
	dir := realTempDir(t)
	for name, body := range map[string]string{
		"a.md":    "- [ ] a\n- [x] b\n## [ ] h\n",
		"f.txt":   "one\ntwo\n",
		"01-a.md": "",
		"02-b.md": "",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// refusedCase is a call that must be refused: message lists the words the
// error message must name, and help a word one help entry must name.
type refusedCase struct {
	name    string
	args    func(dir string) []string
	message []string
	help    string
}

var refusedCases = []refusedCase{
	{"highest positional", func(string) []string {
		return []string{"highest", "stray"}
	}, []string{"stray"}, "--path"},
	// Epic 39: runHighest read --path only when --paths was empty, so
	// `highest --path /nonexistent --paths .` exited 0 having searched only
	// --paths. Both orders are refused, and so is an explicit --path equal to
	// its default ".", because what matters is that the flag was passed.
	{"highest --path and --paths", func(d string) []string {
		return []string{"highest", "--path", filepath.Join(d, "nonexistent"), "--paths", d}
	}, []string{"--path", "--paths"}, "--paths"},
	{"highest --paths then --path", func(d string) []string {
		return []string{"highest", "--paths", d, "--path", d}
	}, []string{"--path", "--paths"}, "--paths"},
	{"highest --path . and --paths", func(d string) []string {
		return []string{"highest", "--path", ".", "--paths", d}
	}, []string{"--path", "--paths"}, "--paths"},
	{"count positional", func(d string) []string {
		return []string{"count", "stray", "--lines", "--path", d}
	}, []string{"stray"}, "--path"},
	{"lines and checkboxes", func(d string) []string {
		return []string{"count", "--lines", "--checkboxes", "--path", d}
	}, []string{"--lines", "--checkboxes"}, "--mode"},
	{"lines and files", func(d string) []string {
		return []string{"count", "--lines", "--files", "--path", d}
	}, []string{"--lines", "--files"}, "--mode"},
	{"checkboxes and files", func(d string) []string {
		return []string{"count", "--checkboxes", "--files", "--path", d}
	}, []string{"--checkboxes", "--files"}, "--mode"},
	{"mode lines and checkboxes", func(d string) []string {
		return []string{"count", "--mode", "lines", "--checkboxes", "--path", d}
	}, []string{"--mode", "--checkboxes"}, "--mode"},
	{"mode files and lines", func(d string) []string {
		return []string{"count", "--mode", "files", "--lines", "--path", d}
	}, []string{"--mode", "--lines"}, "--mode"},
	{"all three legacy flags", func(d string) []string {
		return []string{"count", "--checkboxes", "--lines", "--files", "--path", d}
	}, []string{"--checkboxes", "--lines", "--files"}, "--mode"},
	{"mode repeated with different values", func(d string) []string {
		return []string{"count", "--mode", "lines", "--mode", "files", "--path", d}
	}, []string{"lines", "files"}, "--mode"},
	{"pattern outside files mode", func(d string) []string {
		return []string{"count", "--lines", "--path", d, "--pattern", "x"}
	}, []string{"--pattern", "files"}, ""},
	// Release gate round 2: the refusal used to test the pattern's value,
	// so an explicitly supplied empty --pattern slipped past it and
	// counted lines with exit 0 while the help and changelog say the flag
	// is always refused outside files mode. What matters is that the flag
	// was passed, not what it holds.
	{"empty pattern outside files mode", func(d string) []string {
		return []string{"count", "--lines", "--path", d, "--pattern", ""}
	}, []string{"--pattern", "files"}, ""},
	{"style outside checkboxes mode", func(d string) []string {
		return []string{"count", "--lines", "--path", d, "--style", "list"}
	}, []string{"--style", "checkboxes"}, ""},
}

// Defends epic 27: `highest stray` described the working directory, `count
// stray --lines` counted as if the word were not there, `count` given two
// modes ran one and dropped the other, and `count` given --pattern or --style
// outside the mode that reads it ignored the flag. All exited 0, so the
// caller got an answer to a question it did not ask. Each must be a usage
// error (exit 2) whose message names the cause, in TOON, --json and --plain,
// with a help entry pointing at the flag that does what was meant.
func TestCountAndHighestRefuseWhatTheyWouldIgnore(t *testing.T) {
	dir := argsFixture(t)
	for _, c := range refusedCases {
		t.Run(c.name, func(t *testing.T) {
			base := c.args(dir)

			code, stdout, _ := runCLI(t, base...)
			if code != 2 {
				t.Errorf("TOON: exit %d, want 2: %q", code, stdout)
			}
			if !strings.HasPrefix(stdout, "error: true\n") {
				t.Errorf("TOON: want error: true, got %q", stdout)
			}
			var msgLine, helpLine string
			for _, line := range strings.Split(stdout, "\n") {
				switch {
				case strings.HasPrefix(line, "message: "):
					msgLine = line
				case strings.HasPrefix(line, "help["):
					helpLine = line
				}
			}
			checkMessage(t, "TOON", msgLine, c.message)
			if helpLine == "" || !strings.Contains(helpLine, c.help) {
				t.Errorf("TOON: want a help list naming %q, got %q", c.help, stdout)
			}

			code, stdout, _ = runCLI(t, append(base, "--json")...)
			if code != 2 {
				t.Errorf("--json: exit %d, want 2: %q", code, stdout)
			}
			var got struct {
				Error   bool     `json:"error"`
				Message string   `json:"message"`
				Help    []string `json:"help"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("--json: stdout is not JSON: %v: %q", err, stdout)
			}
			if !got.Error {
				t.Errorf("--json: want \"error\": true, got %q", stdout)
			}
			checkMessage(t, "--json", got.Message, c.message)
			if !anyContains(got.Help, c.help) {
				t.Errorf("--json: want a help entry naming %q, got %q", c.help, got.Help)
			}

			code, stdout, _ = runCLI(t, append(base, "--plain")...)
			if code != 2 {
				t.Errorf("--plain: exit %d, want 2: %q", code, stdout)
			}
			first, _, _ := strings.Cut(stdout, "\n")
			msg, ok := strings.CutPrefix(first, "Error: ")
			if !ok {
				t.Errorf("--plain: want an Error: line, got %q", stdout)
			}
			checkMessage(t, "--plain", msg, c.message)
		})
	}
}

func checkMessage(t *testing.T, format, msg string, want []string) {
	t.Helper()
	if msg == "" {
		t.Errorf("%s: no error message", format)
		return
	}
	for _, w := range want {
		if !strings.Contains(msg, w) {
			t.Errorf("%s: message %q does not name %q", format, msg, w)
		}
	}
}

// anyContains reports whether some entry contains word; an empty word asks
// only that the list is not empty.
func anyContains(entries []string, word string) bool {
	for _, e := range entries {
		if strings.Contains(e, word) {
			return true
		}
	}
	return false
}

// acceptedCase is a call that must still succeed: same is a spelling whose
// output it must match byte for byte in every format, and count the count
// --json must report (for highest, how many numbered entries it saw). same
// must be a different spelling: a call compared against itself matches even
// when the flag is ignored.
type acceptedCase struct {
	name  string
	args  func(dir string) []string
	same  func(dir string) []string
	count int
}

var acceptedCases = []acceptedCase{
	{"highest --path", func(d string) []string {
		return []string{"highest", "--path", d}
	}, func(d string) []string {
		return []string{"highest", "--paths", d}
	}, 2},
	{"highest --paths", func(d string) []string {
		return []string{"highest", "--paths", d}
	}, func(d string) []string {
		return []string{"highest", "--path", d}
	}, 2},
	{"mode and the same legacy flag", func(d string) []string {
		return []string{"count", "--mode", "lines", "--lines", "--path", d}
	}, func(d string) []string {
		return []string{"count", "--mode", "lines", "--path", d}
	}, 5},
	{"mode spelled twice", func(d string) []string {
		return []string{"count", "--mode", "lines", "--mode", "lines", "--path", d}
	}, func(d string) []string {
		return []string{"count", "--mode", "lines", "--path", d}
	}, 5},
	{"--lines alone", func(d string) []string {
		return []string{"count", "--lines", "--path", d}
	}, func(d string) []string {
		return []string{"count", "--mode", "lines", "--path", d}
	}, 5},
	{"--checkboxes alone", func(d string) []string {
		return []string{"count", "--checkboxes", "--path", d}
	}, func(d string) []string {
		return []string{"count", "--mode", "checkboxes", "--path", d}
	}, 3},
	{"--files alone", func(d string) []string {
		return []string{"count", "--files", "--path", d}
	}, func(d string) []string {
		return []string{"count", "--mode", "files", "--path", d}
	}, 4},
	{"--pattern in files mode", func(d string) []string {
		return []string{"count", "--files", "--pattern", "*.md", "--path", d}
	}, func(d string) []string {
		return []string{"count", "--mode", "files", "--pattern", "*.md", "--path", d}
	}, 3},
	{"--style in checkboxes mode", func(d string) []string {
		return []string{"count", "--checkboxes", "--style", "list", "--path", d}
	}, func(d string) []string {
		return []string{"count", "--mode", "checkboxes", "--style", "list", "--path", d}
	}, 2},
}

// Defends the other side of epic 27: the refusals must not reach a call that
// was never ambiguous. `highest --path` and `--paths`, a mode given once
// through --mode and again through its own legacy flag or the same --mode,
// each legacy flag alone, and --pattern or --style in the mode that reads it
// still exit 0 and print what the plain spelling prints. The count pins the
// payload, so a control that printed nothing would not pass as unchanged.
func TestCountAndHighestStillAcceptOneMeaning(t *testing.T) {
	dir := argsFixture(t)
	for _, c := range acceptedCases {
		t.Run(c.name, func(t *testing.T) {
			for _, format := range [][]string{nil, {"--json"}, {"--plain"}} {
				code, stdout, stderr := runCLI(t, append(c.args(dir), format...)...)
				_, want, _ := runCLI(t, append(c.same(dir), format...)...)
				if code != 0 || stderr != "" {
					t.Errorf("%v: exit %d stderr %q, want 0 and empty: %q", format, code, stderr, stdout)
				}
				if stdout == "" || stdout != want {
					t.Errorf("%v: output %q, want %q", format, stdout, want)
				}
			}

			_, stdout, _ := runCLI(t, append(c.args(dir), "--json")...)
			var got struct {
				Count int    `json:"count"`
				Next  string `json:"next"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("--json: %v: %q", err, stdout)
			}
			if got.Count != c.count {
				t.Errorf("count %d, want %d: %s", got.Count, c.count, stdout)
			}
			if c.args(dir)[0] == "highest" && got.Next != "03" {
				t.Errorf("highest: next %q, want 03: %s", got.Next, stdout)
			}
		})
	}
}
