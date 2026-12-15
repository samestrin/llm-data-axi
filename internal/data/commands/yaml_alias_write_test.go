package commands

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Defends the write paths against the shared expansion the reader caches.
// readYAMLAsMap resolves every alias of an anchor to the one cached object,
// which is the right shape for a read, but set and multiset fall back to
// mutating the decoded map directly, so a write through one alias changed
// the anchor and every other alias of it: `yaml multiset --file f one.c 3`
// exited 0 and persisted `c: 3` under `base`, `one` and `two`, rewriting
// keys the caller did not name — the false-success shape this repository
// refuses. The mutation paths now copy the decoded document first, so no
// container is shared between two references when anything is set.
func TestYAMLWriteThroughAnAliasChangesOnlyTheNamedKey(t *testing.T) {
	const doc = "base: &base {a: 1}\none: *base\ntwo: *base\n"

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"set", []string{"yaml", "set", "--file", "", "one.c", "3"}},
		{"multiset", []string{"yaml", "multiset", "--file", "", "one.c", "3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := createTestYAML(t, dir, doc)
			tc.args[3] = file

			code, stdout, stderr := runCLI(t, tc.args...)
			if code != 0 {
				t.Fatalf("%v: exit %d, %q%q", tc.args, code, stdout, stderr)
			}

			// The named key is written where the caller put it.
			if got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "one.c", "--plain"); got != "one.c: 3\n" {
				t.Errorf("get one.c: output %q, want one.c: 3", got)
			}

			// The anchor and the untouched alias stay as the file defined
			// them; before the detach they all carried the write.
			if got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "base.a", "--plain"); got != "base.a: 1\n" {
				t.Errorf("get base.a: output %q, want base.a: 1; the write reached the anchor the caller did not name", got)
			}
			if got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "two.a", "--plain"); got != "two.a: 1\n" {
				t.Errorf("get two.a: output %q, want two.a: 1; the write reached an alias the caller did not name", got)
			}
			for _, untouched := range []string{"base.c", "two.c"} {
				code, stdout, stderr := runCLI(t, "yaml", "get", "--file", file, untouched)
				if code == 0 || !strings.Contains(stdout+stderr, "key not found") {
					t.Errorf("get %s: exit %d, %q%q; the write leaked under an alias the caller did not name", untouched, code, stdout, stderr)
				}
			}
		})
	}
}

// Defends the same detach on the sequence shape: an alias of an anchored
// sequence shares the cached expansion exactly the way a mapping alias
// does, so a write at an index of one alias must not rewrite the anchor's
// element.
func TestYAMLWriteThroughASequenceAliasChangesOnlyTheNamedAlias(t *testing.T) {
	const doc = "xs: &xs [1, 2]\nys: *xs\n"

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"set", []string{"yaml", "set", "--file", "", "ys.0", "9"}},
		{"multiset", []string{"yaml", "multiset", "--file", "", "ys.0", "9"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := createTestYAML(t, dir, doc)
			tc.args[3] = file

			code, stdout, stderr := runCLI(t, tc.args...)
			if code != 0 {
				t.Fatalf("%v: exit %d, %q%q", tc.args, code, stdout, stderr)
			}

			if got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "ys.0", "--plain"); got != "ys.0: 9\n" {
				t.Errorf("get ys.0: output %q, want ys.0: 9", got)
			}
			// The anchored sequence keeps its first element: before the
			// detach, writing ys.0 also rewrote xs[0].
			if got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "xs.0", "--plain"); got != "xs.0: 1\n" {
				t.Errorf("get xs.0: output %q, want xs.0: 1; the write reached the anchor the caller did not name", got)
			}
		})
	}
}

// Defends the YAML write fallback against exponential alias DAG expansion. A
// tiny source document can otherwise require 2^18 container copies here and
// 2^40 with only a few more lines. Both set and multiset must refuse the write
// at the documented budget and leave the original file untouched.
func TestYAMLWriteRefusesExcessiveAliasExpansion(t *testing.T) {
	for _, shape := range []string{"sequence", "mapping"} {
		var doc strings.Builder
		if shape == "sequence" {
			doc.WriteString("a1: &a1 [_]\n")
			for level := 2; level <= 18; level++ {
				fmt.Fprintf(&doc, "a%d: &a%d [*a%d, *a%d]\n", level, level, level-1, level-1)
			}
		} else {
			doc.WriteString("a1: &a1 {v: _}\n")
			for level := 2; level <= 18; level++ {
				fmt.Fprintf(&doc, "a%d: &a%d {l: *a%d, r: *a%d}\n", level, level, level-1, level-1)
			}
		}
		doc.WriteString("a: 1\n")
		original := doc.String()

		for _, command := range []string{"set", "multiset"} {
			t.Run(shape+"/"+command, func(t *testing.T) {
				file := createTestYAML(t, t.TempDir(), original)
				code, stdout, stderr := runCLI(t, "yaml", command, "--file", file, "a.b", "x", "--json")
				if code != 1 {
					t.Fatalf("exit %d, want 1; stdout=%q stderr=%q", code, stdout, stderr)
				}
				if !strings.Contains(stdout+stderr, "alias expansion exceeds 100000 containers") {
					t.Errorf("error does not name the expansion budget: %q%q", stdout, stderr)
				}
				if strings.Contains(stdout, `"status":"ok"`) {
					t.Errorf("refused write reported success: %q", stdout)
				}
				contents, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if string(contents) != original {
					t.Errorf("refused write changed the file\ngot:\n%s\nwant:\n%s", contents, original)
				}
			})
		}
	}
}
