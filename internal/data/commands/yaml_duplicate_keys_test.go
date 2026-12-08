package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Defends duplicate-key rejection across the yaml readers. The typed decode
// the source-spelling reader replaced rejected `a: 1\na: 2` with "mapping
// key already defined", hiding the earlier definition behind exit 0 and
// last-write-wins being the failure the old decoder called out. goccy's
// parser rejects the shape before the AST conversion runs, so the end-to-end
// tests pin that every consumer of readYAMLAsMap keeps refusing it: a get,
// a multiget, a dry-run preview and a map-based write, none of which may
// answer with the second definition as if the first were absent.
func TestYAMLReadersRejectDuplicateKeys(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "d.yaml")
	if err := os.WriteFile(file, []byte("a: 1\na: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "get", args: []string{"yaml", "get", "--file", file, "a"}},
		{name: "multiget", args: []string{"yaml", "multiget", "--file", file, "a"}},
		{name: "set dry run", args: []string{"yaml", "set", "--file", file, "a", "3", "--dry-run"}},
		{name: "set map fallback", args: []string{"yaml", "set", "--file", file, "b.c", "3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := runCLI(t, tc.args...)
			if code != 1 {
				t.Fatalf("%v exited %d with stdout %q; a duplicate key must fail, not answer with the last definition", tc.args, code, stdout)
			}
			if !strings.Contains(stdout+stderr, "already defined") {
				t.Errorf("%v: the error must say the key is already defined, got %q%q", tc.args, stdout, stderr)
			}
			after, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Errorf("%v: the file was written despite the duplicate-key refusal", tc.args)
			}
		})
	}
}

// Defends the conversion itself: no YAML source can reach
// yamlASTValueWithAnchors with a duplicate key, because the parser refuses
// to produce one, but the conversion is a public path in its own right (the
// release-gate audit asked for the rejection here), and a mapping assembled
// any other way — a future parser change, or a caller building nodes — must
// not silently overwrite the earlier definition. The mapping is spliced from
// two parsed documents so every token is real.
func TestYAMLASTValueRejectsDuplicateExplicitKeys(t *testing.T) {
	one, err := parser.ParseBytes([]byte("a: 1\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	two, err := parser.ParseBytes([]byte("a: 2\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	dup := one.Docs[0].Body.(*ast.MappingNode)
	dup.Values = append(dup.Values, two.Docs[0].Body.(*ast.MappingNode).Values...)
	if _, err := yamlASTValue(dup); err == nil {
		t.Fatal("a mapping with two explicit `a` keys converted with no error; the second definition would overwrite the first")
	} else if !strings.Contains(err.Error(), "already defined") {
		t.Errorf("the error must say the key is already defined, got %q", err.Error())
	}
}
