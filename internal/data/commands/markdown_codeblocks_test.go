package commands

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// codeblocksJSON runs markdown codeblocks under --json and decodes the result.
func codeblocksJSON(t *testing.T, args ...string) MarkdownCodeblocksResult {
	t.Helper()
	code, stdout, stderr := runMarkdownCLI(t, append([]string{"markdown", "codeblocks", "--json"}, args...)...)
	if code != 0 || stderr != "" {
		t.Fatalf("markdown codeblocks %v: exit %d, stderr %q, stdout %q", args, code, stderr, stdout)
	}
	var r MarkdownCodeblocksResult
	if err := json.Unmarshal([]byte(stdout), &r); err != nil {
		t.Fatalf("stdout is not a codeblocks document: %v: %q", err, stdout)
	}
	return r
}

// codeblocksListJSON runs markdown codeblocks --list under --json and decodes
// the result.
func codeblocksListJSON(t *testing.T, args ...string) MarkdownCodeblocksList {
	t.Helper()
	code, stdout, stderr := runMarkdownCLI(t, append([]string{"markdown", "codeblocks", "--list", "--json"}, args...)...)
	if code != 0 || stderr != "" {
		t.Fatalf("markdown codeblocks --list %v: exit %d, stderr %q, stdout %q", args, code, stderr, stdout)
	}
	var l MarkdownCodeblocksList
	if err := json.Unmarshal([]byte(stdout), &l); err != nil {
		t.Fatalf("stdout is not a codeblocks list document: %v: %q", err, stdout)
	}
	return l
}

func codeblocksEqual(got, want []MarkdownCodeblock) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// The fixture this file shares: every shape the issue names, in one file.
// The expected blocks are the ones llm-support (llm-tools main 7802edf,
// internal/support/commands/markdown.go runMdCodeblocks, regex
// `(?s)```(\w*)\n(.*?)```) prints for the same content, probed against a
// build of that commit. This test is the parity requirement: llm-data must
// not find more or less than llm-tools finds.
var codeblocksFixture = strings.Join([]string{
	"Intro.",
	"",
	"```go",
	"fmt.Println(\"one\")",
	"```",
	"",
	"```",
	"plain block",
	"```",
	"",
	"~~~python",
	"tilde code",
	"~~~",
	"",
	"```js",
	"nested start",
	"```",
	"inner tail",
	"```",
	"",
	"```ruby",
	"unclosed",
	"",
	"```rust",
	"last block",
	"```",
}, "\n") + "\n"

// Defends the llm-tools parity the issue asks for: a fence with a language,
// a fence without one (reported as "(no language)"), and a trailing blank
// line inside the fence is trimmed from the code. Numbers run over the
// blocks that are listed, 1-based. Block 4 is the llm-tools shape this
// fixture exists to pin: the fence after "inner tail" opens a block with
// no language whose code is empty, because it is closed immediately by the
// ```ruby fence's backticks, and the ruby fence then never opens a block of
// its own; the rust fence after it does. llm-support prints these five for
// the same file (probed on a build of llm-tools 7802edf).
func TestMarkdownCodeblocksExtractsFencedBlocks(t *testing.T) {
	r := codeblocksJSON(t, writeMarkdown(t, "doc.md", codeblocksFixture))
	want := []MarkdownCodeblock{
		{Number: 1, Language: "go", Code: "fmt.Println(\"one\")"},
		{Number: 2, Language: "(no language)", Code: "plain block"},
		{Number: 3, Language: "js", Code: "nested start"},
		{Number: 4, Language: "(no language)", Code: ""},
		{Number: 5, Language: "rust", Code: "last block"},
	}
	if !codeblocksEqual(r.Blocks, want) || r.Total != 5 {
		t.Fatalf("blocks = %+v total %d, want %+v total 5", r.Blocks, r.Total, want)
	}
}

// Defends the llm-tools scan edge cases the issue names, so llm-data never
// extracts a block llm-tools does not: a ~~~ fence is not a code block, an
// unclosed fence is not a block, and an info string that is not a bare word
// (c++) does not open a block — but the bare ``` that ends that region does
// open one, closed immediately by the ```js fence, which is then consumed
// and never opens a block of its own. The next block is the fence after
// "inner tail", closed by the last ```. llm-support prints exactly these
// two blocks for the same file (probed on a build of llm-tools 7802edf).
func TestMarkdownCodeblocksMatchesLLMToolsOnEdgeCases(t *testing.T) {
	path := writeMarkdown(t, "edge.md", strings.Join([]string{
		"~~~python",
		"tilde code",
		"~~~",
		"```c++",
		"not a block",
		"```",
		"```js",
		"nested start",
		"```",
		"inner tail",
		"```",
		"```ruby",
		"unclosed",
	}, "\n")+"\n")
	r := codeblocksJSON(t, path)
	want := []MarkdownCodeblock{
		{Number: 1, Language: "(no language)", Code: ""},
		{Number: 2, Language: "(no language)", Code: "inner tail"},
	}
	if !codeblocksEqual(r.Blocks, want) || r.Total != 2 {
		t.Fatalf("blocks = %+v total %d, want %+v total 2, as llm-tools finds", r.Blocks, r.Total, want)
	}
}

// Defends the empty state the repo states and llm-tools drops: a zero-byte
// file says blocks: [] and total: 0 with exit 0 in every format, not an
// empty document that reads as if nothing ran.
func TestMarkdownCodeblocksZeroByteFile(t *testing.T) {
	path := writeMarkdown(t, "empty.md", "")

	code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", path)
	if code != 0 || !toonEmpty(stdout, "blocks") || !toonEmpty(stdout, "total") {
		t.Fatalf("TOON: exit %d, want blocks empty and total 0: %q", code, stdout)
	}

	r := codeblocksJSON(t, path)
	if r.Blocks == nil || len(r.Blocks) != 0 || r.Total != 0 {
		t.Fatalf("--json: blocks = %+v total %d, want [] and 0", r.Blocks, r.Total)
	}

	code, stdout, _ = runMarkdownCLI(t, "markdown", "codeblocks", "--plain", path)
	if code != 0 || !hasLine(stdout, "TOTAL: 0") {
		t.Fatalf("--plain: exit %d, want the line TOTAL: 0: %q", code, stdout)
	}
}

// Defends --language: the filter matches the fence's language
// case-insensitively and renumbers the blocks it keeps, and a filter that
// matches nothing is an empty result that says so, not an error and not a
// silent success with no keys.
func TestMarkdownCodeblocksLanguageFilter(t *testing.T) {
	path := writeMarkdown(t, "doc.md", strings.Join([]string{
		"```go",
		"one",
		"```",
		"```python",
		"two",
		"```",
		"```GO",
		"three",
		"```",
	}, "\n")+"\n")

	r := codeblocksJSON(t, "--language", "Go", path)
	want := []MarkdownCodeblock{
		{Number: 1, Language: "go", Code: "one"},
		{Number: 2, Language: "GO", Code: "three"},
	}
	if !codeblocksEqual(r.Blocks, want) || r.Total != 2 {
		t.Fatalf("filtered blocks = %+v total %d, want %+v total 2", r.Blocks, r.Total, want)
	}

	r = codeblocksJSON(t, "--language", "rust", path)
	if len(r.Blocks) != 0 || r.Total != 0 {
		t.Fatalf("no-match filter: blocks = %+v total %d, want none", r.Blocks, r.Total)
	}
	code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", "--language", "rust", path)
	if code != 0 || !toonEmpty(stdout, "blocks") || !toonEmpty(stdout, "total") {
		t.Fatalf("no-match filter TOON: exit %d, want blocks empty and total 0: %q", code, stdout)
	}
}

// Defends --language "" being refused rather than ignored: a filter that
// names no language filters nothing, and a caller would believe it filtered.
// The repo refuses flags with no value; llm-tools ran them as no filter.
func TestMarkdownCodeblocksRefusesAnEmptyLanguage(t *testing.T) {
	path := writeMarkdown(t, "doc.md", "```go\none\n```\n")
	code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", "--language", "", path)
	if code != 2 || !strings.Contains(stdout, "language") {
		t.Fatalf("--language \"\": exit %d, want 2 naming the flag: %q", code, stdout)
	}
}

// Defends --list: the numbers and languages stay, the code is dropped in
// every format, so a caller cannot mistake a dropped key for empty code.
func TestMarkdownCodeblocksListDropsTheCode(t *testing.T) {
	path := writeMarkdown(t, "doc.md", "```go\none\n```\n\n```\ntwo\n```\n")

	l := codeblocksListJSON(t, path)
	if len(l.Blocks) != 2 || l.Blocks[0].Number != 1 || l.Blocks[0].Language != "go" || l.Total != 2 {
		t.Fatalf("--json --list = %+v, want go first and total 2", l)
	}

	code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", "--list", "--json", path)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil || code != 0 {
		t.Fatalf("--json --list: exit %d, %v: %q", code, err, stdout)
	}
	for _, b := range doc["blocks"].([]any) {
		if _, has := b.(map[string]any)["code"]; has {
			t.Errorf("--list must drop the code key, got %q", stdout)
		}
	}

	code, stdout, _ = runMarkdownCLI(t, "markdown", "codeblocks", "--list", path)
	if code != 0 || strings.Contains(stdout, "one") || strings.Contains(stdout, "two") {
		t.Fatalf("TOON --list: exit %d, want no code: %q", code, stdout)
	}

	code, stdout, _ = runMarkdownCLI(t, "markdown", "codeblocks", "--plain", "--list", path)
	if code != 0 || !hasLine(stdout, "Block 1: go") || !hasLine(stdout, "Block 2: (no language)") || !hasLine(stdout, "TOTAL: 2") {
		t.Fatalf("--plain --list: exit %d, want Block lines and TOTAL: 2: %q", code, stdout)
	}
}

// Defends the three output modes: TOON rows carry each block's code,
// language and number plus the total, --json the same as fields, --plain
// llm-tools' framed text with the total added, and --min shortens --json.
func TestMarkdownCodeblocksOutputModes(t *testing.T) {
	path := writeMarkdown(t, "doc.md", "```go\none\n```\n\n```js\ntwo\n```\n")

	code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", path)
	if code != 0 {
		t.Fatalf("TOON: exit %d: %q", code, stdout)
	}
	for _, want := range []string{"blocks[2]{code,language,number}:", "go", "js", "total: 2"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("TOON missing %q:\n%s", want, stdout)
		}
	}

	r := codeblocksJSON(t, path)
	want := []MarkdownCodeblock{
		{Number: 1, Language: "go", Code: "one"},
		{Number: 2, Language: "js", Code: "two"},
	}
	if !codeblocksEqual(r.Blocks, want) || r.Total != 2 {
		t.Errorf("--json = %+v, want %+v total 2", r, want)
	}

	code, stdout, _ = runMarkdownCLI(t, "markdown", "codeblocks", "--plain", path)
	if code != 0 {
		t.Fatalf("--plain: exit %d: %q", code, stdout)
	}
	for _, wantLine := range []string{
		strings.Repeat("=", 60),
		"CODE BLOCK 1: go",
		"one",
		"CODE BLOCK 2: js",
		"two",
		"TOTAL: 2",
	} {
		if !hasLine(stdout, wantLine) {
			t.Errorf("--plain missing the line %q:\n%s", wantLine, stdout)
		}
	}

	code, stdout, _ = runMarkdownCLI(t, "markdown", "codeblocks", "--json", "--min", path)
	if code != 0 || !strings.Contains(stdout, `"total":2`) || strings.Contains(stdout, "\n  ") {
		t.Errorf("--json --min: exit %d, want compact JSON with the total: %q", code, stdout)
	}
}

// Defends the bad-path contract: a missing file and a directory are exit 1
// with an error document naming the path as the caller gave it, never an
// empty block list.
func TestMarkdownCodeblocksBadPathNamesThePath(t *testing.T) {
	dir := realTempDir(t)
	missing := filepath.Join(dir, "nope.md")
	for _, tc := range []struct{ name, path, reason string }{
		{"missing", missing, "not found"},
		{"directory", dir, "directory"},
	} {
		for _, mode := range []string{"", "--json", "--plain"} {
			args := []string{"markdown", "codeblocks", tc.path}
			if mode != "" {
				args = append(args, mode)
			}
			code, stdout, stderr := runMarkdownCLI(t, args...)
			if code != 1 || stderr != "" {
				t.Errorf("%s %s: exit %d stderr %q, want 1 and nothing on stderr", tc.name, mode, code, stderr)
			}
			if !strings.Contains(stdout, tc.path) || !strings.Contains(stdout, tc.reason) {
				t.Errorf("%s %s: want an error naming %s (%s), got %q", tc.name, mode, tc.path, tc.reason, stdout)
			}
		}
	}
}

// Defends naming the path as given: a relative path is reported relative,
// not resolved to an absolute one the caller never typed.
func TestMarkdownCodeblocksMissingRelativePathIsReportedAsGiven(t *testing.T) {
	t.Chdir(realTempDir(t))
	code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", "--json", "docs/nope.md")
	if code != 1 || !strings.Contains(stdout, `"file not found: docs/nope.md"`) {
		t.Fatalf("exit %d, want 1 with file not found: docs/nope.md: %q", code, stdout)
	}
}

// Defends the argument count being a usage error (exit 2), not a runtime
// failure or a help page with exit 0.
func TestMarkdownCodeblocksArgumentErrors(t *testing.T) {
	if code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks"); code != 2 {
		t.Errorf("no file: exit %d, want 2: %q", code, stdout)
	}
	if code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", "a.md", "b.md"); code != 2 {
		t.Errorf("two files: exit %d, want 2: %q", code, stdout)
	}
}

// Defends the no-path contract: codeblocks prints no path, so --absolute is
// refused as a usage error rather than accepted and ignored.
func TestMarkdownCodeblocksRejectsAbsolute(t *testing.T) {
	path := writeMarkdown(t, "doc.md", "```go\none\n```\n")
	if code, stdout, _ := runMarkdownCLI(t, "markdown", "codeblocks", "--absolute", path); code != 2 {
		t.Errorf("--absolute: exit %d, want 2: %q", code, stdout)
	}
}

// Defends the published contract against the release-gate round 2 finding:
// the command help and the v2.2.0 changelog say an indented fence is not a
// block, but the unanchored llm-tools scan counted a backtick fence inside
// an indented block. The opening fence must start a line within
// CommonMark's three leading spaces, so this differs from llm-tools on
// purpose. The fixture is the issue's: two go blocks, one unlabelled block,
// one tilde fence, one indented fence and one unclosed fence — 3 blocks,
// and --language go keeps 2.
func TestMarkdownCodeblocksIndentedFenceIsNotABlock(t *testing.T) {
	path := writeMarkdown(t, "indented.md", strings.Join([]string{
		"```go",
		"one",
		"```",
		"",
		"```go",
		"two",
		"```",
		"",
		"```",
		"three",
		"```",
		"",
		"~~~",
		"tilde is not a block",
		"~~~",
		"",
		"    ```go",
		"    an indented fence is inside an indented block,",
		"    so it is not a code block",
		"    ```",
		"",
		"```go",
		"unclosed",
	}, "\n")+"\n")

	r := codeblocksJSON(t, path)
	want := []MarkdownCodeblock{
		{Number: 1, Language: "go", Code: "one"},
		{Number: 2, Language: "go", Code: "two"},
		{Number: 3, Language: "(no language)", Code: "three"},
	}
	if !codeblocksEqual(r.Blocks, want) || r.Total != 3 {
		t.Fatalf("blocks = %+v total %d, want %+v total 3: the indented, tilde and unclosed fences must not open blocks", r.Blocks, r.Total, want)
	}

	filtered := codeblocksJSON(t, "--language", "go", path)
	want = []MarkdownCodeblock{
		{Number: 1, Language: "go", Code: "one"},
		{Number: 2, Language: "go", Code: "two"},
	}
	if !codeblocksEqual(filtered.Blocks, want) || filtered.Total != 2 {
		t.Fatalf("--language go: blocks = %+v total %d, want %+v total 2", filtered.Blocks, filtered.Total, want)
	}
}

// Defends the 0-to-3 column half of the same contract: a fence indented by
// one to three spaces still opens a block, so the anchor cannot be widened
// to "column 0 only" to pass the indented-fence test.
func TestMarkdownCodeblocksFenceWithinThreeSpacesIsABlock(t *testing.T) {
	path := writeMarkdown(t, "shallow.md", strings.Join([]string{
		" ```go",
		"one space",
		" ```",
		"",
		"  ```go",
		"two spaces",
		"  ```",
		"",
		"   ```go",
		"three spaces",
		"   ```",
	}, "\n")+"\n")

	// The code keeps the closing fence's leading spaces: the lazy close
	// ends at the closing backticks wherever they sit on the line, exactly
	// as llm-tools' unanchored close did.
	r := codeblocksJSON(t, path)
	want := []MarkdownCodeblock{
		{Number: 1, Language: "go", Code: "one space\n "},
		{Number: 2, Language: "go", Code: "two spaces\n  "},
		{Number: 3, Language: "go", Code: "three spaces\n   "},
	}
	if !codeblocksEqual(r.Blocks, want) || r.Total != 3 {
		t.Fatalf("blocks = %+v total %d, want %+v total 3: a fence at columns 1 to 3 opens a block", r.Blocks, r.Total, want)
	}
}

// Defends the v2.2.0 gate finding markdown-codeblocks-crlf-input: the
// opening fence needed "\n" straight after the language, so in a CRLF file
// the "\r" stopped every match and a file with a Go block reported total: 0
// with exit 0, the same answer as a file with no blocks. A CRLF file must
// list the same blocks, with the same code, as its LF twin: no "\r" is left
// on the language or on any line of the code.
func TestMarkdownCodeblocksReadsCRLFFiles(t *testing.T) {
	lf := strings.Join([]string{
		"# Doc",
		"",
		"```go",
		"package main",
		"",
		"func main() {}",
		"```",
		"",
		"```",
		"plain",
		"```",
	}, "\n") + "\n"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")

	want := []MarkdownCodeblock{
		{Number: 1, Language: "go", Code: "package main\n\nfunc main() {}"},
		{Number: 2, Language: "(no language)", Code: "plain"},
	}
	for name, content := range map[string]string{"lf.md": lf, "crlf.md": crlf} {
		r := codeblocksJSON(t, writeMarkdown(t, name, content))
		if !codeblocksEqual(r.Blocks, want) || r.Total != 2 {
			t.Errorf("%s: blocks = %+v total %d, want %+v total 2", name, r.Blocks, r.Total, want)
		}
	}

	l := codeblocksListJSON(t, "--language", "go", writeMarkdown(t, "crlf-list.md", crlf))
	if l.Total != 1 || len(l.Blocks) != 1 || l.Blocks[0].Language != "go" {
		t.Errorf("--list --language go on a CRLF file = %+v, want the one go block", l)
	}
}

// Defends the owner's parity decision: behavior stays llm-tools-compatible, so
// help must describe the lazy scan instead of claiming nested fences are
// understood. An unrecognized opener can leave its closer to open a later block.
func TestMarkdownCodeblocksHelpDescribesTheLazyScan(t *testing.T) {
	root := NewRootCmd()
	root.SetArgs([]string{"markdown", "codeblocks", "--help"})
	var out strings.Builder
	root.SetOut(&out)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	help := strings.Join(strings.Fields(out.String()), " ")
	want := "The scan does not track nesting: an unrecognized opener can leave its closing fence to open a later block."
	if !strings.Contains(help, want) {
		t.Errorf("codeblocks help does not describe the lazy scan %q:\n%s", want, out.String())
	}
	if strings.Contains(help, "a fence inside another block's code is not a block") {
		t.Errorf("codeblocks help still overstates nesting behavior:\n%s", out.String())
	}
}

// Defends a finding from reviewing the v2.2.0 gate: the other markdown
// subcommands drop a leading UTF-8 byte order mark, but codeblocks did not,
// so a fence on the first line of a BOM file missed the ^ anchor and the
// file reported total: 0 with exit 0.
func TestMarkdownCodeblocksReadsAFileWithABOM(t *testing.T) {
	r := codeblocksJSON(t, writeMarkdown(t, "bom.md", "\xef\xbb\xbf```go\r\nfmt.Println(1)\r\n```\r\n"))
	want := []MarkdownCodeblock{{Number: 1, Language: "go", Code: "fmt.Println(1)"}}
	if !codeblocksEqual(r.Blocks, want) || r.Total != 1 {
		t.Fatalf("blocks = %+v total %d, want %+v total 1", r.Blocks, r.Total, want)
	}
}
