package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// yamlTOONRestoreFile holds every number shape the TOON restore must put back:
// a decimal point, an exponent, a plain integer, negatives, and numbers under
// a nested key and inside a list.
const yamlTOONRestoreFile = "a: 1.0\nb: 1e3\nc: 42\nd: -2.50\ne:\n  f: 1.0\ng: [1e3, -7]\n"

// Defends epic 32's restore across a multi-key result: each number is carried
// through go-axi as a quoted placeholder and put back by text replacement, so
// any number left unrestored would print as a quoted string instead of bare
// with its source spelling.
func TestYAMLMultigetTOONRestoresEveryNumberSpelling(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), yamlTOONRestoreFile)
	got := runYAMLScalarCommand(t, "yaml", "multiget", "--file", file, "a", "b", "c", "d", "e", "g")
	want := "a: 1.0\nb: 1e3\nc: 42\nd: -2.50\ne:\n  f: 1.0\ng[2]: 1e3,-7\n"
	if got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

// swapYAMLTOONQuotePlaceholder makes the restore look for a needle go-axi never
// writes, standing in for a go-axi upgrade that quotes strings differently.
func swapYAMLTOONQuotePlaceholder(t *testing.T) {
	t.Helper()
	saved := yamlTOONQuotePlaceholder
	yamlTOONQuotePlaceholder = func(s string) string { return "<" + s + ">" }
	t.Cleanup(func() { yamlTOONQuotePlaceholder = saved })
}

// Defends epic 32 acceptance criterion 1: when the encoded text does not
// contain a placeholder's expected spelling, the restore used to find nothing
// and print the placeholder as the number's value with exit 0. The encoder
// must return an error and write no placeholder.
func TestYAMLTOONUnrestoredPlaceholderIsError(t *testing.T) {
	t.Run("encoder", func(t *testing.T) {
		swapYAMLTOONQuotePlaceholder(t)
		var out bytes.Buffer
		err := encodeYAMLTOONValue(&out, map[string]interface{}{
			"a": json.Number("1.0"),
			"e": map[string]interface{}{"f": json.Number("-2.50")},
			"g": []interface{}{json.Number("1e3")},
		})
		if err == nil {
			t.Errorf("unrestored placeholder returned no error; output %q", out.String())
		}
		if strings.Contains(out.String(), "llm-data-yaml-number") {
			t.Errorf("output carries a placeholder: %q", out.String())
		}
	})
	t.Run("multiget", func(t *testing.T) {
		swapYAMLTOONQuotePlaceholder(t)
		restoreOutputMode(t)
		file := createTestYAML(t, t.TempDir(), yamlTOONRestoreFile)
		root := NewRootCmd()
		root.SetArgs([]string{"yaml", "multiget", "--file", file, "a", "e", "g"})
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		if err := root.Execute(); err == nil {
			t.Errorf("unrestored placeholder exited 0; output %q", out.String())
		}
		if strings.Contains(out.String(), "llm-data-yaml-number") {
			t.Errorf("output carries a placeholder: %q", out.String())
		}
	})
}
