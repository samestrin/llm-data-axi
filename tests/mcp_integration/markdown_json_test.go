package mcp_integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Defends epic 20 T6 end to end (and EST-11125's codeblocks tool): each
// new tool, asked for format "axi", must return the TOON the CLI itself
// prints for the same arguments, not JSON. The llm-tools server appended
// --json --min to every command, so a client asking for TOON got JSON with
// exit 0; comparing to the CLI's own output (and naming a key line) means an
// empty, JSON or garbled reply cannot pass.
func TestNewToolsReturnTheCLIsTOONOverStdio(t *testing.T) {
	cli, _ := builtBinaries(t)
	dir := resolvedTempDir(t)
	md := filepath.Join(dir, "plan.md")
	js := filepath.Join(dir, "data.json")
	plan := "---\ntitle: Plan\ntags: [a, b]\n---\n# Plan\n\n## Tasks\n\n- [x] one\n- [ ] two\n\n```\n# not a header\n- [ ] not a task\n```\n\n## Notes\n\nlast\n"
	if err := os.WriteFile(md, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(js, []byte(`{"users":[{"name":"ada"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		tool    string
		args    map[string]interface{}
		cliArgs []string
		keyLine string
	}{
		{"llm_data_markdown_headers", map[string]interface{}{"file": md},
			[]string{"markdown", "headers", md}, "total: 3"},
		{"llm_data_markdown_section", map[string]interface{}{"file": md, "title": "Tasks"},
			[]string{"markdown", "section", md, "Tasks"}, "title: Tasks"},
		{"llm_data_markdown_frontmatter", map[string]interface{}{"file": md},
			[]string{"markdown", "frontmatter", md}, "title: Plan"},
		{"llm_data_markdown_tasks", map[string]interface{}{"file": md},
			[]string{"markdown", "tasks", md}, "total: 2"},
		{"llm_data_markdown_codeblocks", map[string]interface{}{"file": md},
			[]string{"markdown", "codeblocks", md}, "total: 1"},
		{"llm_data_markdown_codeblocks", map[string]interface{}{"file": md, "list": true},
			[]string{"markdown", "codeblocks", "--list", md}, "total: 1"},
		{"llm_data_json_query", map[string]interface{}{"file": js, "path": "users[0].name"},
			[]string{"json", "query", js, "users[0].name"}, "value: ada"},
	}
	for _, c := range cases {
		t.Run(c.tool, func(t *testing.T) {
			want, err := exec.Command(cli, c.cliArgs...).Output()
			if err != nil {
				t.Fatalf("%s %q: %v", cli, c.cliArgs, err)
			}
			args := map[string]interface{}{"format": "axi"}
			for k, v := range c.args {
				args[k] = v
			}
			got, isError := callText(t, c.tool, args)
			if isError {
				t.Fatalf("%s returned an error: %q", c.tool, got)
			}
			if json.Valid([]byte(strings.TrimSpace(got))) {
				t.Errorf("%s with format=axi returned JSON: %q", c.tool, got)
			}
			if !strings.Contains(got, c.keyLine) {
				t.Errorf("%s output has no %q line: %q", c.tool, c.keyLine, got)
			}
			if strings.TrimSpace(got) != strings.TrimSpace(string(want)) {
				t.Errorf("%s over MCP differs from the CLI:\n--- mcp\n%s\n--- cli\n%s", c.tool, got, want)
			}
		})
	}
}

// Defends the v2.2.0 gate finding markdown-codeblocks-crlf-input over MCP:
// the llm_data_markdown_codeblocks tool reads the file through the same
// scan, and a CRLF file with a go block answered total: 0 as a success. The
// tool must find the block, and its code must carry no "\r".
func TestMarkdownCodeblocksToolReadsCRLFFiles(t *testing.T) {
	builtBinaries(t)
	md := filepath.Join(resolvedTempDir(t), "crlf.md")
	if err := os.WriteFile(md, []byte("# Doc\r\n\r\n```go\r\nfmt.Println(1)\r\nreturn\r\n```\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, isError := callText(t, "llm_data_markdown_codeblocks", map[string]interface{}{"file": md, "format": "json"})
	if isError {
		t.Fatalf("llm_data_markdown_codeblocks returned an error: %q", got)
	}
	var r struct {
		Blocks []struct {
			Language string `json:"language"`
			Code     string `json:"code"`
		} `json:"blocks"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal([]byte(got), &r); err != nil {
		t.Fatalf("reply is not a codeblocks document: %v: %q", err, got)
	}
	if r.Total != 1 || len(r.Blocks) != 1 || r.Blocks[0].Language != "go" || r.Blocks[0].Code != "fmt.Println(1)\nreturn" {
		t.Fatalf("CRLF file over MCP = %+v, want one go block with code %q", r, "fmt.Println(1)\nreturn")
	}
}
