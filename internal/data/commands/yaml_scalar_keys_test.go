package commands

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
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
					wantMessage := `mapping key "` + tc.key + `" already defined`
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
