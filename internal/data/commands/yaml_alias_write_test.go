package commands

import (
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
