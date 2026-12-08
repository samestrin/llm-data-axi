package commands

import (
	"os"
	"path/filepath"
	"testing"
)

// Defends the map-based write fallbacks against re-typing untouched numbers.
// The source-spelling reader represents untagged numbers as json.Number,
// whose spelling is exactly what the file spelled, but goccy marshals a
// json.Number as a quoted string: `yaml set --file c.yaml a.b x` on
// `a: 1\nb: 2.0\n` took the map fallback (a is a scalar, so the tree insert
// cannot create a key under it) and rewrote b as the string "2.0" — and 42 as
// "42" — while reporting set. The typed decode the reader replaced never
// re-typed a number as a string on these paths. Both set and multiset share
// writeYAMLFile, so both are asserted on the untouched bytes.
func TestYAMLSetMapFallbackKeepsUntouchedNumbers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before string
		want   string
	}{
		{name: "float spelling", before: "a: 1\nb: 2.0\n", want: "a:\n  b: x\nb: 2.0\n"},
		{name: "integer", before: "a: 1\nnum: 42\n", want: "a:\n  b: x\nnum: 42\n"},
		{name: "sequence", before: "a: 1\nlist: [1, 2.0]\n", want: "a:\n  b: x\nlist:\n  - 1\n  - 2.0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "c.yaml")
			if err := os.WriteFile(file, []byte(tc.before), 0o644); err != nil {
				t.Fatal(err)
			}
			if code, _, _ := runCLI(t, "yaml", "set", "--file", file, "a.b", "x"); code != 0 {
				t.Fatalf("yaml set a.b x exited %d on %q", code, tc.before)
			}
			got, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("file after set = %q, want %q; an untouched number was re-typed", string(got), tc.want)
			}
		})
	}
}

// The multiset fallback rewrites the whole file from the same map, so the
// same re-typing reached it; the same assertion keeps it honest too.
func TestYAMLMultisetMapFallbackKeepsUntouchedNumbers(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(file, []byte("a: 1\nb: 2.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI(t, "yaml", "multiset", "--file", file, "a.b", "x"); code != 0 {
		t.Fatalf("yaml multiset a.b x exited %d", code)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if want := "a:\n  b: x\nb: 2.0\n"; string(got) != want {
		t.Errorf("file after multiset = %q, want %q; an untouched number was re-typed", string(got), want)
	}
}

// Defends the raw-number guardrail: only a valid JSON number is emitted
// raw, so a value that is not one (a future caller, not today's reader) is
// refused instead of written as whatever its bytes happen to spell.
func TestYAMLRawNumberRefusesANonNumber(t *testing.T) {
	out, err := yamlRawNumber("2.0").MarshalYAML()
	if err != nil || string(out) != "2.0" {
		t.Errorf("MarshalYAML(2.0) = %q, %v; want 2.0 with no error", string(out), err)
	}
	if _, err := yamlRawNumber("2.0 # not a number").MarshalYAML(); err == nil {
		t.Error("a non-number was emitted raw; anything but a valid JSON number must be refused")
	}
}
