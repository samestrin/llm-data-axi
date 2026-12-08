package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Defends the release-gate round 2 yaml-key finding: mapping keys were
// stored from their source syntax whenever the key was not a plain string,
// so the canonical valid document `!!map { ? !!str "explicit": !!str
// "entry" }` was keyed by `!!str "explicit"` and `yaml get explicit`
// reported key-not-found for a key the file defines. Tagged, anchored and
// alias keys decode to their YAML value the way the typed decoder this
// reader replaced keyed its maps, and every consumer of the shared reader
// (get, multiget, the dry-run preview) sees the decoded key.
func TestYAMLKeysDecodeFromTheirValueNotTheirSyntax(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		key     string
		want    string
	}{
		{"canonical tagged flow map", "!!map { ? !!str \"explicit\": !!str \"entry\" }\n", "explicit", "entry"},
		{"tagged block key", "!!str a: 2\n", "a", "2"},
		{"explicit tagged key", "? !!str a\n: 2\n", "a", "2"},
		{"anchored key", "? &k keyname\n: v\n", "keyname", "v"},
		{"alias key", "a: &a c\n? *a\n: b\n", "c", "b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := createTestYAML(t, dir, tc.content)

			// get: the decoded key must be found and its value printed.
			got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, tc.key, "--plain")
			if want := tc.key + ": " + tc.want + "\n"; got != want {
				t.Errorf("get %s: output %q, want %q; the key was stored as its source syntax", tc.key, got, want)
			}

			// multiget shares the reader, so it must find the key too: the
			// pre-fix run failed the whole read with key-not-found.
			multi := runYAMLScalarCommand(t, "yaml", "multiget", "--file", file, tc.key, "--json")
			if !strings.Contains(multi, `"`+tc.key+`"`) {
				t.Errorf("multiget %s: output %q, want the key found; it was stored as its source syntax", tc.key, multi)
			}
		})
	}

	// The alias key must not shadow its own anchor: in `a: &a c\n? *a\n: b`
	// the alias key is the anchor's value `c`, and `a` still reads as `c`.
	t.Run("alias key does not shadow its anchor", func(t *testing.T) {
		dir := t.TempDir()
		file := createTestYAML(t, dir, "a: &a c\n? *a\n: b\n")
		if got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "a", "--plain"); got != "a: c\n" {
			t.Errorf("get a: output %q, want a: c", got)
		}
	})
}

// Defends the duplicate-key invariant against the same hole: `a: 1` and
// `!!str a: 2` name the same key, so together they are a duplicate. The
// parser already refuses the shape in a parsed file (the end-to-end
// document below), but the AST conversion is a public path in its own
// right, and it compared the keys' source syntax, which would store `a`
// and `!!str a` as two different keys in a mapping built any other way.
func TestYAMLASTValueRejectsDuplicateKeysAcrossSpellings(t *testing.T) {
	dir := t.TempDir()
	file := createTestYAML(t, dir, "a: 1\n!!str a: 2\n")
	code, stdout, stderr := runCLI(t, "yaml", "get", "--file", file, "a")
	if code != 1 || !strings.Contains(stdout+stderr, "already defined") {
		t.Errorf("get on a document defining `a` twice: exit %d, output %q%q; want a duplicate-key failure", code, stdout, stderr)
	}

	plain, err := parser.ParseBytes([]byte("a: 1\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	tagged, err := parser.ParseBytes([]byte("!!str a: 2\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	// Each document's tokens are real; the mapping is spliced so the parser
	// cannot refuse it first.
	dup := plain.Docs[0].Body.(*ast.MappingNode)
	dup.Values = append(dup.Values, tagged.Docs[0].Body.(*ast.MappingNode).Values...)
	if _, err := yamlASTValue(dup); err == nil {
		t.Fatal("a mapping holding `a: 1` and `!!str a: 2` converted with no error; the tagged spelling hid a duplicate")
	} else if !strings.Contains(err.Error(), "already defined") {
		t.Errorf("the error must say the key is already defined, got %q", err.Error())
	}
}

// Defends the release-gate round 2 alias-recursion finding: alias
// resolution walked the anchor AST with no record of what was in progress
// or finished, so a self-recursive alias such as `a: &a {b: *a}` recursed
// until the stack was exhausted. The cut-off matches the typed decoder
// this reader replaced, whose self-recursion handling reads the alias as
// null: `yaml get a` answers `{b: null}` instead of crashing the process.
func TestYAMLSelfRecursiveAliasCutsOffLikeTheTypedDecoder(t *testing.T) {
	dir := t.TempDir()
	file := createTestYAML(t, dir, "a: &a {b: *a}\n")
	got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "a", "--json")
	if want := `{"key":"a","value":{"b":null}}` + "\n"; got != want {
		t.Errorf("get a: output %q, want %q", got, want)
	}
}

// Defends the exponential half of the same finding: a chain that aliases
// an earlier anchor twice at every level (`a: &a [_]`, `b: &b [*a,*a]`,
// `c: &c [*b,*b]`, ...) used to re-walk the whole chain per alias, so even
// reading the first key expanded 2^n sub-anchors and a small valid file
// hung. A finished expansion is reused now, so the read of any key —
// including the chain's first anchor, on a chain deeper than any
// exponential walk could finish — completes.
func TestYAMLAliasChainReadsTheFirstAnchorWithoutExpandingItAll(t *testing.T) {
	var doc strings.Builder
	doc.WriteString("a1: &a1 [_]\n")
	doc.WriteString("s1: &s1 [_]\ns2: &s2 [*s1,*s1]\ns3: &s3 [*s2,*s2]\n")
	for level := 2; level <= 40; level++ {
		fmt.Fprintf(&doc, "a%d: &a%d [*a%d,*a%d]\n", level, level, level-1, level-1)
	}
	dir := t.TempDir()
	file := createTestYAML(t, dir, doc.String())
	if got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "s1", "--plain"); got != "s1: [_]\n" {
		t.Errorf("get s1: output %q, want _", got)
	}
	// A small chain keeps its shape: s2 aliases s1 twice and s3 aliases s2
	// twice, and the values are the expansions the anchors define.
	got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "s3", "--json")
	if want := `{"key":"s3","value":[[["_"],["_"]],[["_"],["_"]]]}` + "\n"; got != want {
		t.Errorf("get s3: output %q, want %q", got, want)
	}
}

// Defends the dry-run preview against the same reader: a preview on the
// canonical tagged document reports the value under the decoded key, not a
// preview of a key the caller did not type.
func TestYAMLDryRunPreviewsTheDecodedKey(t *testing.T) {
	dir := t.TempDir()
	file := createTestYAML(t, dir, "!!map { ? !!str \"explicit\": !!str \"entry\" }\n")
	code, stdout, stderr := runCLI(t, "yaml", "set", "--file", file, "explicit", "new", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run: exit %d, %q%q", code, stdout, stderr)
	}
	var preview struct {
		Changes []struct {
			Key      string      `json:"key"`
			OldValue interface{} `json:"old_value"`
			NewValue interface{} `json:"new_value"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(stdout), &preview); err != nil {
		t.Fatalf("dry-run output is not JSON: %v: %q", err, stdout)
	}
	if len(preview.Changes) != 1 || preview.Changes[0].OldValue != "entry" || preview.Changes[0].NewValue != "new" {
		t.Errorf("dry-run changes = %+v, want old entry and new value under the decoded key", preview.Changes)
	}
}
