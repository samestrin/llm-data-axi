package mcp_integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defends the MCP count tool against dropping the caller's pattern. The
// handler used to drop `pattern` outside files mode and return a successful
// line count, so a call that sent mode "lines" with a real path and a
// pattern `*.go` was answered as if the pattern had never been sent: an
// accepted input silently ignored, the false-success shape this repository
// refuses everywhere else. The pattern now reaches the CLI, whose
// files-mode-only validation makes the call an error naming --pattern and
// the mode that reads it.
func TestCountPatternOutsideFilesModeIsAnErrorNotASuccess(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(f, []byte("line one\nline two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, isErr := callText(t, "llm_data_count", map[string]interface{}{
		"mode":    "lines",
		"path":    f,
		"pattern": "*.go",
	})
	if !isErr {
		t.Fatalf("count with mode lines and a pattern succeeded; the pattern was dropped and a line count returned:\n%s", text)
	}
	if !strings.Contains(text, "--pattern") {
		t.Errorf("the error does not name --pattern, so the caller cannot correct the call:\n%s", text)
	}
	if !strings.Contains(text, "files") {
		t.Errorf("the error does not name files mode, the mode that reads --pattern:\n%s", text)
	}
	if strings.Contains(text, "count:") {
		t.Errorf("the error still reports a count:\n%s", text)
	}
}

// In files mode the pattern is still forwarded and the count honours it.
func TestCountPatternInFilesModeFiltersTheCount(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text, isErr := callText(t, "llm_data_count", map[string]interface{}{
		"mode":    "files",
		"path":    dir,
		"pattern": "*.go",
	})
	if isErr {
		t.Fatalf("count in files mode with a pattern failed: %s", text)
	}
	if !strings.Contains(text, "count: 1") || strings.Contains(text, "count: 2") {
		t.Errorf("count with pattern *.go = %q, want 1 (only a.go)", text)
	}
}
