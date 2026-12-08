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

// Defends YAML-only numeric spellings through the write fallbacks. 0x1F and
// 0777 are numbers the file held that JSON cannot spell, so the reader marks
// them; before the mark, the map fallback re-encoded them as the strings
// `hex: "0x1F"` and `oct: "0777"` while the command reported set — the same
// false-success re-typing as b: "2.0", reproduced by the release-gate review
// on the previous head. The reader still prints the bare spelling, so only
// the written bytes assert here, in both set and multiset, top level and
// nested sequence.
func TestYAMLSetMapFallbackKeepsYAMLOnlyNumbers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before string
		want   string
	}{
		{name: "hex and octal", before: "a: 1\nhex: 0x1F\noct: 0777\n", want: "a:\n  b: x\nhex: 0x1F\noct: 0777\n"},
		{name: "nested sequence", before: "a: 1\nnums:\n  - 0x1F\n  - 0777\n", want: "a:\n  b: x\nnums:\n  - 0x1F\n  - 0777\n"},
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
				t.Errorf("file after set = %q, want %q; an untouched YAML-only number was re-typed as a string", string(got), tc.want)
			}
		})
	}
}

// The multiset fallback rewrites the whole file from the same map, so the
// YAML-only spellings must survive it too.
func TestYAMLMultisetMapFallbackKeepsYAMLOnlyNumbers(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(file, []byte("a: 1\nhex: 0x1F\noct: 0777\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI(t, "yaml", "multiset", "--file", file, "a.b", "x"); code != 0 {
		t.Fatalf("yaml multiset a.b x exited %d", code)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if want := "a:\n  b: x\nhex: 0x1F\noct: 0777\n"; string(got) != want {
		t.Errorf("file after multiset = %q, want %q; an untouched YAML-only number was re-typed as a string", string(got), want)
	}
}

// Defends the marked scalar's own guardrail: only a spelling YAML itself
// reads as a number is emitted raw, so a value that is not one (a future
// caller, not today's reader) is refused instead of written as whatever its
// bytes happen to spell.
func TestYAMLOnlyNumberRefusesANonNumber(t *testing.T) {
	for _, raw := range []string{"0x1F", "0777"} {
		out, err := yamlOnlyNumber(raw).MarshalYAML()
		if err != nil || string(out) != raw {
			t.Errorf("MarshalYAML(%s) = %q, %v; want %s with no error", raw, string(out), err, raw)
		}
	}
	for _, raw := range []string{"2.0 # not a number", "true", ""} {
		if _, err := yamlOnlyNumber(raw).MarshalYAML(); err == nil {
			t.Errorf("MarshalYAML(%q) emitted a non-number raw; it must be refused", raw)
		}
	}
}
