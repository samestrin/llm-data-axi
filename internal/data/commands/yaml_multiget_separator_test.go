package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/samestrin/llm-data-axi/v2/pkg/output"
)

// separatorYAML holds the three keys every row below reads.
const separatorYAML = `
a: alpha
b: bravo
c: charlie
`

// Defends --separator against being accepted and never read (epic 31): the
// plain --min branch printed each value with Fprintln, so
// `--plain --min --separator ,` printed one value per line and exited 0.
func TestYamlMultigetSeparatorJoinsPlainMinValues(t *testing.T) {
	path := createTestYAML(t, realTempDir(t), separatorYAML)

	code, stdout, stderr := runCLI(t, "yaml", "multiget", "--file", path, "a", "b", "c", "--plain", "--min", "--separator", ",")
	if code != 0 {
		t.Fatalf("exit %d, want 0; stdout %q stderr %q", code, stdout, stderr)
	}
	if want := "alpha,bravo,charlie\n"; stdout != want {
		t.Errorf("--separator ,: got %q, want %q", stdout, want)
	}
}

// Defends the default --plain --min output against the separator fix: a call
// without --separator must print one value per line, byte for byte as before.
func TestYamlMultigetPlainMinDefaultIsOneValuePerLine(t *testing.T) {
	path := createTestYAML(t, realTempDir(t), separatorYAML)

	code, stdout, stderr := runCLI(t, "yaml", "multiget", "--file", path, "a", "b", "c", "--plain", "--min")
	if code != 0 {
		t.Fatalf("exit %d, want 0; stdout %q stderr %q", code, stdout, stderr)
	}
	if want := "alpha\nbravo\ncharlie\n"; stdout != want {
		t.Errorf("default separator: got %q, want %q", stdout, want)
	}
}

// Defends --separator against being silently ignored where it cannot apply
// (epic 31, Q1: refuse, as count --pattern does). Under TOON, --json, or
// --plain without --min the flag changed nothing and the call exited 0, so a
// caller believed its separator was used.
func TestYamlMultigetSeparatorOutsidePlainMinIsAUsageError(t *testing.T) {
	path := createTestYAML(t, realTempDir(t), separatorYAML)
	base := []string{"yaml", "multiget", "--file", path, "a", "b", "c", "--separator", ","}

	for _, tc := range []struct {
		name  string
		extra []string
	}{
		{"toon", nil},
		{"json", []string{"--json"}},
		{"plain without min", []string{"--plain"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append(append([]string{}, base...), tc.extra...)

			code, stdout, stderr := runCLI(t, args...)
			if code != 2 {
				t.Errorf("exit %d, want 2; stdout %q stderr %q", code, stdout, stderr)
			}
			msg := stdout + stderr
			if !strings.Contains(msg, "--separator") || !strings.Contains(msg, "--plain --min") {
				t.Errorf("error should name --separator and --plain --min, got %q", msg)
			}
			for _, value := range []string{"alpha", "bravo", "charlie"} {
				if strings.Contains(stdout, value) {
					t.Errorf("refused call still printed value %q: %q", value, stdout)
				}
			}

			// The exit 2 must come from a typed usage error, not a message
			// that happens to match a usage marker.
			restoreOutputMode(t)
			root := NewRootCmd()
			root.SetArgs(args)
			root.SetOut(new(bytes.Buffer))
			root.SetErr(new(bytes.Buffer))
			root.SilenceUsage, root.SilenceErrors = true, true
			var usage *output.UsageError
			if err := root.Execute(); !errors.As(err, &usage) {
				t.Errorf("want an output.UsageError, got %T %v", err, err)
			}
		})
	}
}

// Defends the multiget --help against advertising an all-string --json
// object (epic 31): since epic 26 --json keeps numbers, booleans and null
// typed, and an example showing only strings tells a caller otherwise. The
// --separator usage must also say where the flag applies.
func TestYamlMultigetHelpShowsTypedJSONAndSeparatorScope(t *testing.T) {
	restoreOutputMode(t)
	root := NewRootCmd()
	root.SetArgs([]string{"yaml", "multiget", "--help"})
	var out bytes.Buffer
	root.SetOut(&out)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	var example string
	for _, line := range strings.Split(out.String(), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "--json:"); ok {
			example = strings.TrimSpace(rest)
			break
		}
	}
	var obj map[string]interface{}
	if err := json.Unmarshal([]byte(example), &obj); err != nil {
		t.Fatalf("--json example %q is not a JSON object: %v", example, err)
	}
	var number, boolean, null bool
	for _, v := range obj {
		switch v.(type) {
		case float64:
			number = true
		case bool:
			boolean = true
		case nil:
			null = true
		}
	}
	if !number || !boolean || !null {
		t.Errorf("--json example %q should show a number, a boolean and null", example)
	}

	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "--separator") {
			if !strings.Contains(line, "--plain --min") {
				t.Errorf("--separator usage should say it applies to --plain --min: %q", line)
			}
		}
	}
}
