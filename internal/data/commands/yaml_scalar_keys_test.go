package commands

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Defends decoded scalar-key lookup without changing the source-spelling
// contract for values. A plain hexadecimal key was stored as "0x10", although
// the typed decoder keyed it as "16", so reading the key the decoded mapping
// actually contains reported key-not-found.
func TestYAMLPlainNumericKeysUseDecodedLookup(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		key     string
		want    string
	}{
		{name: "hexadecimal key and numeric value", content: "0x10: 0x1F\n", key: "16", want: `{"key":"16","value":"0x1F"}` + "\n"},
		{name: "leading-zero key and decimal value", content: "01: 1.0\n", key: "1", want: `{"key":"1","value":1.0}` + "\n"},
		{name: "integral float key and hexadecimal value", content: "1.0: 0x10\n", key: "1", want: `{"key":"1","value":"0x10"}` + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			code, stdout, stderr := runCLI(t, "yaml", "get", "--file", file, tc.key, "--json")
			if code != 0 || stderr != "" || stdout != tc.want {
				t.Errorf("get %s: exit %d, stdout %q, stderr %q; want exit 0 and %q", tc.key, code, stdout, stderr, tc.want)
			}
		})
	}
}

// Defends duplicate detection after scalar keys decode. These pairs are the
// same key to the typed decoder in either source order; accepting either one
// leaves two source spellings that can silently disagree with typed lookup.
func TestYAMLReadersRejectDecodedScalarKeyCollisions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		key     string
	}{
		{name: "decimal then hexadecimal", content: "16: decimal\n0x10: hex\n", key: "16"},
		{name: "hexadecimal then decimal", content: "0x10: hex\n16: decimal\n", key: "16"},
		{name: "leading zero then decimal", content: "01: octal\n1: decimal\n", key: "1"},
		{name: "decimal then leading zero", content: "1: decimal\n01: octal\n", key: "1"},
		{name: "integral float then integer", content: "1.0: float\n1: integer\n", key: "1"},
		{name: "integer then integral float", content: "1: integer\n1.0: float\n", key: "1"},
		{name: "anchored hexadecimal then decimal", content: "? &k 0x10\n: anchored\n16: plain\n", key: "16"},
		{name: "decimal then anchored hexadecimal", content: "16: plain\n? &k 0x10\n: anchored\n", key: "16"},
		{name: "aliased hexadecimal then decimal", content: "anchor: &k 0x10\n? *k\n: aliased\n16: plain\n", key: "16"},
		{name: "decimal then aliased hexadecimal", content: "anchor: &k 0x10\n16: plain\n? *k\n: aliased\n", key: "16"},
		{name: "literal then quoted content", content: "? |\n  foo\n: literal\n\"foo\\n\": quoted\n", key: "foo\n"},
		{name: "quoted content then literal", content: "\"foo\\n\": quoted\n? |\n  foo\n: literal\n", key: "foo\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, consumer := range []struct {
				name string
				args func(string) []string
			}{
				{name: "get", args: func(file string) []string {
					return []string{"yaml", "get", "--file", file, tc.key}
				}},
				{name: "multiget", args: func(file string) []string {
					return []string{"yaml", "multiget", "--file", file, tc.key}
				}},
				{name: "set dry run", args: func(file string) []string {
					return []string{"yaml", "set", "--file", file, tc.key, "replacement", "--dry-run"}
				}},
				{name: "set map write", args: func(file string) []string {
					return []string{"yaml", "set", "--file", file, "new.nested", "replacement"}
				}},
				{name: "multiset dry run", args: func(file string) []string {
					return []string{"yaml", "multiset", "--file", file, tc.key, "replacement", "--dry-run"}
				}},
				{name: "multiset map write", args: func(file string) []string {
					return []string{"yaml", "multiset", "--file", file, "new.nested", "replacement"}
				}},
			} {
				t.Run(consumer.name, func(t *testing.T) {
					file := createTestYAML(t, t.TempDir(), tc.content)
					args := append(consumer.args(file), "--json")
					code, stdout, stderr := runCLI(t, args...)
					if code != 1 {
						t.Errorf("%v: exit %d, want 1; stdout %q, stderr %q", args, code, stdout, stderr)
					}
					if stderr != "" {
						t.Errorf("%v: stderr = %q, want the structured refusal on stdout", args, stderr)
					}
					var payload struct {
						Error   bool   `json:"error"`
						Message string `json:"message"`
					}
					if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
						t.Fatalf("%v: refusal is not JSON: %v; stdout %q", args, err, stdout)
					}
					wantMessage := "mapping key " + strconvQuote(tc.key) + " already defined"
					if !payload.Error || !strings.Contains(payload.Message, wantMessage) {
						t.Errorf("%v: refusal = %+v, want error true and message containing %q", args, payload, wantMessage)
					}
					after, err := os.ReadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					if string(after) != tc.content {
						t.Errorf("%v: file changed to %q despite the duplicate-key refusal", args, after)
					}
				})
			}
		})
	}
}

// Defends writes through a decoded key. The syntax tree contains only 0x10,
// so inserting the caller's key 16 would create the very collision the reader
// rejects; the write must instead update the one decoded mapping entry.
func TestYAMLWritesThroughDecodedScalarKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		args func(string) []string
	}{
		{name: "set", args: func(file string) []string {
			return []string{"yaml", "set", "--file", file, "16", "updated"}
		}},
		{name: "multiset", args: func(file string) []string {
			return []string{"yaml", "multiset", "--file", file, "16", "updated"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "0x10: 0x1F\n")
			code, stdout, stderr := runCLI(t, tc.args(file)...)
			if code != 0 {
				t.Fatalf("write through decoded key: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]interface{}
			if err := yaml.Unmarshal(content, &decoded); err != nil {
				t.Fatalf("write left an ambiguous mapping: %v; content %q", err, content)
			}
			if len(decoded) != 1 || decoded["16"] != "updated" {
				t.Errorf("decoded mapping = %#v, want only key 16 with updated value", decoded)
			}
		})
	}
}

// Defends numeric normalization against over-refusal and against applying the
// value decoder's exponent formatting to keys. goccy's typed decoder keeps an
// exponent key's source spelling, so 1e3 and 1000 are distinct; hexadecimal 16
// and decimal 17 are distinct too.
func TestYAMLDecodedScalarKeysKeepDistinctMappings(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), "0x10: hex\n17: decimal\n1e3: exponent\n1000: thousand\n")
	for _, tc := range []struct {
		key  string
		want string
	}{
		{key: "16", want: `"hex"`},
		{key: "17", want: `"decimal"`},
		{key: "1e3", want: `"exponent"`},
		{key: "1000", want: `"thousand"`},
	} {
		t.Run(tc.key, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "yaml", "get", "--file", file, tc.key, "--json")
			want := `{"key":` + strconvQuote(tc.key) + `,"value":` + tc.want + "}\n"
			if code != 0 || stderr != "" || stdout != want {
				t.Errorf("get %s: exit %d, stdout %q, stderr %q; want exit 0 and %q", tc.key, code, stdout, stderr, want)
			}
		})
	}
}

// Defends wrapped scalar keys against the value reader's source-spelling
// contract. Anchors and aliases must key a hexadecimal scalar by its typed
// value, just as the direct scalar and the typed YAML decoder do.
func TestYAMLWrappedNumericKeysUseDecodedLookup(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "anchored hexadecimal", content: "? &k 0x10\n: value\n"},
		{name: "aliased hexadecimal", content: "anchor: &k 0x10\n? *k\n: value\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			code, stdout, stderr := runCLI(t, "yaml", "get", "--file", file, "16", "--json")
			want := `{"key":"16","value":"value"}` + "\n"
			if code != 0 || stderr != "" || stdout != want {
				t.Errorf("get 16: exit %d, stdout %q, stderr %q; want exit 0 and %q", code, stdout, stderr, want)
			}
		})
	}
}

// Defends nested writes against a decoded ancestor/source-key mismatch. The
// leaf does not exist yet, but its decoded parent does: inserting into the
// source tree under 16 beside 0x10 would report success on an unreadable file.
func TestYAMLWritesThroughDecodedScalarAncestors(t *testing.T) {
	for _, tc := range []struct {
		name string
		args func(string) []string
	}{
		{name: "set", args: func(file string) []string {
			return []string{"yaml", "set", "--file", file, "16.child", "updated"}
		}},
		{name: "multiset", args: func(file string) []string {
			return []string{"yaml", "multiset", "--file", file, "16.child", "updated"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "0x10:\n  a: 1\n")
			code, stdout, stderr := runCLI(t, tc.args(file)...)
			if code != 0 {
				t.Fatalf("write through decoded ancestor: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]interface{}
			if err := yaml.Unmarshal(content, &decoded); err != nil {
				t.Fatalf("write left an ambiguous mapping: %v; content %q", err, content)
			}
			if len(decoded) != 1 {
				t.Fatalf("decoded mapping = %#v, want only key 16", decoded)
			}
			parent, ok := decoded["16"].(map[string]interface{})
			if !ok || len(parent) != 2 || parent["child"] != "updated" || parent["a"] == nil {
				t.Errorf("decoded parent = %#v, want existing a and child updated under key 16", decoded["16"])
			}
		})
	}
}

// Defends block scalar mapping keys against their AST source representation.
// LiteralNode is a ScalarNode, but GetValue includes the block marker and
// indentation; a mapping key is the decoded content, including wrapped keys.
func TestYAMLBlockScalarKeysUseDecodedContent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "literal", content: "? |\n  foo\n: value\n"},
		{name: "folded", content: "? >\n  foo\n: value\n"},
		{name: "anchored literal", content: "? &k |\n  foo\n: value\n"},
		{name: "aliased literal", content: "anchor: &k |\n  foo\n? *k\n: value\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			code, stdout, stderr := runCLI(t, "yaml", "get", "--file", file, "foo\n", "--json")
			want := `{"key":` + strconvQuote("foo\n") + `,"value":"value"}` + "\n"
			if code != 0 || stderr != "" || stdout != want {
				t.Errorf("get block key: exit %d, stdout %q, stderr %q; want exit 0 and %q", code, stdout, stderr, want)
			}
		})
	}
}

// Defends writes through block scalar keys. Source-tree insertion beside the
// literal would create invalid or ambiguous YAML instead of updating its one
// decoded content key.
func TestYAMLWritesThroughBlockScalarKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		args func(string) []string
	}{
		{name: "set", args: func(file string) []string {
			return []string{"yaml", "set", "--file", file, "foo\n", "updated"}
		}},
		{name: "multiset", args: func(file string) []string {
			return []string{"yaml", "multiset", "--file", file, "foo\n", "updated"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "? |\n  foo\n: value\nother: 0x1F\n")
			code, stdout, stderr := runCLI(t, tc.args(file)...)
			if code != 0 {
				t.Fatalf("write through block scalar key: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]interface{}
			if err := yaml.Unmarshal(content, &decoded); err != nil {
				t.Fatalf("write left invalid or ambiguous YAML: %v; content %q", err, content)
			}
			if len(decoded) != 2 || decoded["foo\n"] != "updated" || decoded["other"] == nil {
				t.Errorf("decoded mapping = %#v, want the block key updated and the other value present", decoded)
			}
			code, stdout, stderr = runCLI(t, "yaml", "get", "--file", file, "other", "--json")
			if code != 0 || stderr != "" || stdout != `{"key":"other","value":"0x1F"}`+"\n" {
				t.Errorf("get other: exit %d, stdout %q, stderr %q; want the source spelling 0x1F preserved", code, stdout, stderr)
			}
		})
	}
}

// Defends the divergence helper's boundary returns, including a known-good
// lookup, so malformed paths and type mismatches cannot be mistaken for a
// decoded-key/source-key mismatch.
func TestYAMLDecodedSegmentsExistBounds(t *testing.T) {
	goodData := map[string]interface{}{"16": []interface{}{"first"}}
	goodSegments := []keySegment{{name: "16"}, {index: 0, isIndex: true}}
	if !yamlDecodedSegmentsExist(goodData, goodSegments) {
		t.Error("a present array element was reported missing")
	}
	for _, tc := range []struct {
		name     string
		data     map[string]interface{}
		segments []keySegment
	}{
		{name: "map where slice expected", data: map[string]interface{}{"16": map[string]interface{}{"a": 1}}, segments: goodSegments},
		{name: "index out of range", data: goodData, segments: []keySegment{{name: "16"}, {index: 5, isIndex: true}}},
		{name: "unresolved negative index", data: goodData, segments: []keySegment{{name: "16"}, {index: -1, isIndex: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if yamlDecodedSegmentsExist(tc.data, tc.segments) {
				t.Errorf("segments %#v were reported present in %#v", tc.segments, tc.data)
			}
		})
	}
}

// Defends the full divergence decision on the same failure paths as the CLI
// writers: these paths need the ordinary map fallback/error handling, not a
// false decoded-key divergence.
func TestYAMLDecodedPathDivergesFailurePaths(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		path    string
	}{
		{name: "map where slice expected", content: "16: {a: 1}\n", path: "16[0].x"},
		{name: "index out of range", content: "16: [a]\n", path: "16[5].x"},
		{name: "negative index path", content: "16: [a]\n", path: "16[-1].x"},
		{name: "malformed path", content: "16: [a]\n", path: "16[.x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.content), 0)
			if err != nil {
				t.Fatal(err)
			}
			value, err := yamlASTValue(file.Docs[0].Body)
			if err != nil {
				t.Fatal(err)
			}
			data := value.(map[string]interface{})
			if yamlDecodedPathDiverges(file, data, tc.path) {
				t.Errorf("path %q was falsely treated as a decoded-key divergence", tc.path)
			}
		})
	}
}

// Defends every raw-write shape against block-key corruption. Replacing or
// inserting an unrelated key must leave the block key's content and value
// intact, including a strip-chomped key whose decoded content has no newline.
func TestYAMLRawWritesPreserveBlockScalarKeys(t *testing.T) {
	for _, tc := range []struct {
		name       string
		content    string
		blockKey   string
		args       func(string) []string
		editedKey  string
		editedWant string
	}{
		{name: "set unrelated existing", content: "? |\n  foo\n: value\nother: 1\n", blockKey: "foo\n", args: func(file string) []string {
			return []string{"yaml", "set", "--file", file, "other", "2"}
		}, editedKey: "other", editedWant: "2"},
		{name: "multiset unrelated existing", content: "? |\n  foo\n: value\nother: 1\n", blockKey: "foo\n", args: func(file string) []string {
			return []string{"yaml", "multiset", "--file", file, "other", "2"}
		}, editedKey: "other", editedWant: "2"},
		{name: "set new key", content: "? |\n  foo\n: value\nother: 1\n", blockKey: "foo\n", args: func(file string) []string {
			return []string{"yaml", "set", "--file", file, "newkey", "5"}
		}, editedKey: "newkey", editedWant: "5"},
		{name: "multiset new key", content: "? |\n  foo\n: value\nother: 1\n", blockKey: "foo\n", args: func(file string) []string {
			return []string{"yaml", "multiset", "--file", file, "newkey", "5"}
		}, editedKey: "newkey", editedWant: "5"},
		{name: "set beside strip chomped key", content: "? |-\n  foo\n: value\nother: 1\n", blockKey: "foo", args: func(file string) []string {
			return []string{"yaml", "set", "--file", file, "other", "2"}
		}, editedKey: "other", editedWant: "2"},
		{name: "multiset beside strip chomped key", content: "? |-\n  foo\n: value\nother: 1\n", blockKey: "foo", args: func(file string) []string {
			return []string{"yaml", "multiset", "--file", file, "other", "2"}
		}, editedKey: "other", editedWant: "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			code, stdout, stderr := runCLI(t, tc.args(file)...)
			if code != 0 {
				t.Fatalf("write beside block key: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]interface{}
			if err := yaml.Unmarshal(content, &decoded); err != nil {
				t.Fatalf("write left invalid YAML: %v; content %q", err, content)
			}
			wantEntries := 2
			if tc.editedKey == "newkey" {
				wantEntries = 3
			}
			if len(decoded) != wantEntries || decoded[tc.blockKey] != "value" {
				t.Errorf("decoded mapping = %#v, want the block key and its value preserved", decoded)
			}
			code, stdout, stderr = runCLI(t, "yaml", "get", "--file", file, tc.blockKey, "--json")
			wantBlock := `{"key":` + strconvQuote(tc.blockKey) + `,"value":"value"}` + "\n"
			if code != 0 || stderr != "" || stdout != wantBlock {
				t.Errorf("get block key: exit %d, stdout %q, stderr %q; want %q", code, stdout, stderr, wantBlock)
			}
			code, stdout, stderr = runCLI(t, "yaml", "get", "--file", file, tc.editedKey, "--json")
			wantEdited := `{"key":` + strconvQuote(tc.editedKey) + `,"value":` + tc.editedWant + "}\n"
			if code != 0 || stderr != "" || stdout != wantEdited {
				t.Errorf("get edited key: exit %d, stdout %q, stderr %q; want %q", code, stdout, stderr, wantEdited)
			}
		})
	}
}

// Defends the newline-key encoder's recursive sequence branch and its
// known-good non-match.
func TestYAMLHasNewlineMappingKeyInsideSequence(t *testing.T) {
	value := []interface{}{map[string]interface{}{"outer": []interface{}{map[string]interface{}{"foo\n": "value"}}}}
	if !yamlHasNewlineMappingKey(value) {
		t.Error("a newline mapping key nested in sequences was not found")
	}
	if yamlHasNewlineMappingKey([]interface{}{map[string]interface{}{"plain": "value"}}) {
		t.Error("plain mapping keys were mistaken for newline keys")
	}
}

// Defends multiset's marshal-failure path: an unencodable value must decline
// the AST write without changing the source file.
func TestYAMLMultisetMarshalFailureLeavesFileUnchanged(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), "a: 1\n")
	handled, err := setValuesPreservingComments(file, []string{"a"}, []interface{}{make(chan int)})
	if handled || err != nil {
		t.Errorf("unencodable multiset: handled=%v, err=%v; want false, nil", handled, err)
	}
	content, readErr := os.ReadFile(file)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(content) != "a: 1\n" {
		t.Errorf("file changed to %q after marshal failure", content)
	}
}

// Defends the raw-write validator's refusal paths: an unrenderable key, a
// scalar document root, and an empty tree must all decline the raw write.
func TestYAMLDecodedMapFromASTRejectsInvalidDocuments(t *testing.T) {
	t.Run("anchored container key", func(t *testing.T) {
		keyDoc, err := parser.ParseBytes([]byte("? &m placeholder\n: v\n"), 0)
		if err != nil {
			t.Fatal(err)
		}
		containerDoc, err := parser.ParseBytes([]byte("{a: b}\n"), 0)
		if err != nil {
			t.Fatal(err)
		}
		mapping := keyDoc.Docs[0].Body.(*ast.MappingNode)
		anchor := mapping.Values[0].Key.(*ast.MappingKeyNode).Value.(*ast.AnchorNode)
		anchor.Value = containerDoc.Docs[0].Body
		if _, ok := yamlDecodedMapFromAST(keyDoc); ok {
			t.Error("an anchored container key passed raw-write validation")
		}
	})
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "scalar root", content: "value\n"},
		{name: "empty document", content: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.content), 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := yamlDecodedMapFromAST(file); ok {
				t.Error("a non-mapping document passed raw-write validation")
			}
		})
	}
}
