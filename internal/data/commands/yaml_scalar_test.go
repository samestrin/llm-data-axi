package commands

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// runYAMLScalar drives yaml get through the real root so TOON, --json and
// --plain take the same flag-publication path as the CLI.
func runYAMLScalar(t *testing.T, file string, flags ...string) string {
	t.Helper()
	return runYAMLScalarCommand(t, append([]string{"yaml", "get", "--file", file, "value"}, flags...)...)
}

func runYAMLScalarCommand(t *testing.T, args ...string) string {
	t.Helper()
	restoreOutputMode(t)
	root := NewRootCmd()
	root.SetArgs(args)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	if err := root.Execute(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out.String())
	}
	return out.String()
}

// yamlScalarSpellings is epic 26's table of source spellings and the value
// each one prints as in TOON, --json and --plain. get and multiget share it.
var yamlScalarSpellings = []struct {
	name     string
	spelling string
	toon     string
	json     string
	plain    string
}{
	{name: "decimal point", spelling: "1.0", toon: "1.0", json: "1.0", plain: "1.0"},
	{name: "hexadecimal", spelling: "0x1F", toon: "0x1F", json: `"0x1F"`, plain: "0x1F"},
	{name: "octal", spelling: "0777", toon: `"0777"`, json: `"0777"`, plain: "0777"},
	{name: "exponent", spelling: "1e3", toon: "1e3", json: "1e3", plain: "1e3"},
	{name: "above two to fifty three", spelling: "9007199254740993", toon: `"9007199254740993"`, json: "9007199254740993", plain: "9007199254740993"},
	{name: "unsigned integer above signed maximum", spelling: "18446744073709551615", toon: `"18446744073709551615"`, json: "18446744073709551615", plain: "18446744073709551615"},
	{name: "integer above unsigned maximum", spelling: "18446744073709551616", toon: `"18446744073709551616"`, json: "18446744073709551616", plain: "18446744073709551616"},
	{name: "integer below signed minimum", spelling: "-9223372036854775809", toon: `"-9223372036854775809"`, json: "-9223372036854775809", plain: "-9223372036854775809"},
	{name: "YAML yes", spelling: "yes", toon: "yes", json: `"yes"`, plain: "yes"},
	{name: "YAML no", spelling: "no", toon: "no", json: `"no"`, plain: "no"},
	{name: "null tilde", spelling: "~", toon: "null", json: "null", plain: ""},
	{name: "JSON true", spelling: "true", toon: "true", json: "true", plain: "true"},
	{name: "JSON false", spelling: "false", toon: "false", json: "false", plain: "false"},
	{name: "JSON null", spelling: "null", toon: "null", json: "null", plain: ""},
	{name: "quoted number", spelling: `"1.0"`, toon: `"1.0"`, json: `"1.0"`, plain: "1.0"},
}

// Defends epic 26's source-spelling contract: typed YAML decoding used to
// print 1.0 as 1, 0x1F as 31, and 0777 as 511. Exact output assertions in all
// three modes turn red if the read path returns the typed value again.
func TestYAMLGetScalarSpellings(t *testing.T) {
	for _, tc := range yamlScalarSpellings {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+tc.spelling+"\n")
			modes := []struct {
				name  string
				flags []string
				want  string
			}{
				{name: "TOON", want: "key: value\nvalue: " + tc.toon + "\n"},
				{name: "JSON", flags: []string{"--json"}, want: `{"key":"value","value":` + tc.json + "}\n"},
				{name: "plain", flags: []string{"--plain"}, want: "value: " + tc.plain + "\n"},
			}
			for _, mode := range modes {
				t.Run(mode.name, func(t *testing.T) {
					if got := runYAMLScalar(t, file, mode.flags...); got != mode.want {
						t.Errorf("output = %q, want %q", got, mode.want)
					}
				})
			}
		})
	}
}

// Defends epic 26 contract item 3: multiget used to stringify every value
// through formatValue, so --json gave "1" for 1.0, "31" for 0x1F and "" for ~
// while get gave the file's spelling. Each row runs get and multiget on the
// same file and requires the same value in every mode, so stringifying
// multiget's results again turns this red.
func TestYAMLMultigetMatchesGetScalarSpellings(t *testing.T) {
	for _, tc := range yamlScalarSpellings {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+tc.spelling+"\n")
			modes := []struct {
				name     string
				flags    []string
				getWant  string
				multiget string
			}{
				{name: "TOON", getWant: "key: value\nvalue: " + tc.toon + "\n", multiget: "value: " + tc.toon + "\n"},
				{name: "JSON", flags: []string{"--json"}, getWant: `{"key":"value","value":` + tc.json + "}\n", multiget: `{"value":` + tc.json + "}\n"},
				{name: "JSON min", flags: []string{"--json", "--min"}, getWant: tc.json + "\n", multiget: "[" + tc.json + "]\n"},
				{name: "plain", flags: []string{"--plain"}, getWant: "value: " + tc.plain + "\n", multiget: "value=" + tc.plain + "\n"},
				{name: "plain min", flags: []string{"--plain", "--min"}, getWant: tc.plain + "\n", multiget: tc.plain + "\n"},
			}
			for _, mode := range modes {
				t.Run(mode.name, func(t *testing.T) {
					if got := runYAMLScalar(t, file, mode.flags...); got != mode.getWant {
						t.Fatalf("get output = %q, want %q", got, mode.getWant)
					}
					got := runYAMLScalarCommand(t, append([]string{"yaml", "multiget", "--file", file, "value"}, mode.flags...)...)
					if got != mode.multiget {
						t.Errorf("multiget output = %q, want %q (get's value)", got, mode.multiget)
					}
				})
			}
		})
	}
}

// Defends multiget's TOON path against the get-only number placeholder: with
// several keys, every raw number must survive and keys must still be quoted.
func TestYAMLMultigetTOONSeveralKeys(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), "\"a: b\": 1.0\nc: 0x1F\nd: [1.0, 2.0]\n")
	got := runYAMLScalarCommand(t, "yaml", "multiget", "--file", file, "a: b", "c", "d")
	want := "\"a: b\": 1.0\nc: 0x1F\nd[2]: 1.0,2.0\n"
	if got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

// Defends the discoverable half of the scalar contract: the command's own
// help must explain why its output differs from a typed YAML decode.
func TestYAMLGetHelpStatesScalarSpellingRule(t *testing.T) {
	root := NewRootCmd()
	root.SetArgs([]string{"yaml", "get", "--help"})
	var out bytes.Buffer
	root.SetOut(&out)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	help := strings.Join(strings.Fields(out.String()), " ")
	want := "Untagged scalars keep the spelling used in the file; YAML numbers JSON cannot represent (such as 0x1F and 0777) are returned as strings."
	if !strings.Contains(help, want) {
		t.Errorf("yaml get --help does not state the scalar spelling rule %q:\n%s", want, out.String())
	}
}

// Defends block scalar content: LiteralNode satisfies ScalarNode, so treating
// it as a plain token returns the | or > indicator instead of the text.
func TestYAMLGetBlockScalarContent(t *testing.T) {
	cases := []struct {
		name    string
		content string
		toon    string
		json    string
		plain   string
	}{
		{
			name:    "literal",
			content: "value: |\n  line one\n  line two\n",
			toon:    `"line one\nline two\n"`,
			json:    `"line one\nline two\n"`,
			plain:   "line one\nline two\n",
		},
		{
			name:    "folded",
			content: "value: >\n  line one\n  line two\n",
			toon:    `"line one line two\n"`,
			json:    `"line one line two\n"`,
			plain:   "line one line two\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			modes := []struct {
				name  string
				flags []string
				want  string
			}{
				{name: "TOON", want: "key: value\nvalue: " + tc.toon + "\n"},
				{name: "JSON", flags: []string{"--json"}, want: `{"key":"value","value":` + tc.json + "}\n"},
				{name: "plain", flags: []string{"--plain"}, want: "value: " + tc.plain + "\n"},
			}
			for _, mode := range modes {
				t.Run(mode.name, func(t *testing.T) {
					if got := runYAMLScalar(t, file, mode.flags...); got != mode.want {
						t.Errorf("output = %q, want %q", got, mode.want)
					}
				})
			}
		})
	}
}

// Defends block scalar chomping at EOF: adding a parser-workaround newline to
// the document must not become content the source file did not contain.
func TestYAMLGetBlockScalarWithoutFinalNewline(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "literal", content: "value: |\n  text"},
		{name: "folded", content: "value: >\n  text"},
		{name: "tagged", content: "value: !!str |\n  text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			if got, want := runYAMLScalar(t, file, "--json"), `{"key":"value","value":"text"}`+"\n"; got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
}

// Defends aliases and YAML merge keys against returning alias punctuation or
// dropping merged values. Explicit keys win regardless of where the merge sits.
func TestYAMLGetAliasesAndMergeKeys(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), `scalar: &s 0x1F
base: &base
  a: 1
other: &other
  a: 2
  b: 4
alias_use: *s
mapping_alias: *base
derived:
  <<: *base
  c: 3
override:
  a: 9
  <<: *base
sequence_merge:
  <<: [*base, *other]
`)
	cases := []struct {
		key  string
		want string
	}{
		{key: "alias_use", want: `"0x1F"`},
		{key: "mapping_alias", want: `{"a":1}`},
		{key: "derived", want: `{"a":1,"c":3}`},
		{key: "derived.a", want: "1"},
		{key: "override.a", want: "9"},
		{key: "sequence_merge", want: `{"a":1,"b":4}`},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, tc.key, "--json")
			want := `{"key":` + strconvQuote(tc.key) + `,"value":` + tc.want + "}\n"
			if got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
}

// Defends explicit YAML tags: unwrapping TagNode without applying it changes
// the requested type, such as turning !!str 123 into a JSON number.
func TestYAMLGetExplicitTags(t *testing.T) {
	cases := []struct {
		name     string
		spelling string
		want     string
	}{
		{name: "string", spelling: "!!str 123", want: `"123"`},
		{name: "null string", spelling: "!!str null", want: `"null"`},
		{name: "tilde string", spelling: "!!str ~", want: `"~"`},
		{name: "empty quoted string", spelling: `!!str ""`, want: `""`},
		{name: "integer", spelling: `!!int "123"`, want: "123"},
		{name: "plain integer", spelling: "!!int 123", want: "123"},
		{name: "unsigned integer", spelling: `!!int "18446744073709551615"`, want: "18446744073709551615"},
		{name: "float", spelling: "!!float 1.0", want: "1"},
		{name: "float with fraction", spelling: "!!float 1.5", want: "1.5"},
		{name: "binary", spelling: "!!binary aGVsbG8=", want: `"aGVsbG8="`},
		{name: "timestamp", spelling: "!!timestamp 2001-12-14", want: `"2001-12-14T00:00:00Z"`},
		{name: "custom tag", spelling: "!Foo 123", want: "123"},
		{name: "sequence", spelling: "!!seq [1.0]", want: "[1.0]"},
		{name: "boolean", spelling: `!!bool "true"`, want: "true"},
		{name: "null", spelling: `!!null ""`, want: "null"},
		{name: "tagged mapping", spelling: "!!map {a: 1.0}", want: `{"a":1.0}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+tc.spelling+"\n")
			got := runYAMLScalar(t, file, "--json")
			want := `{"key":"value","value":` + tc.want + "}\n"
			if got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
}

// Defends source spellings inside sequences and in the other consumers of the
// shared reader, whose dry-run previews and multiget results must not diverge.
func TestYAMLSharedReaderConsumers(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), "value: 0x1F\nvalues: [0x1F, \"1.0\"]\n")
	if got, want := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "values", "--json"), `{"key":"values","value":["0x1F","1.0"]}`+"\n"; got != want {
		t.Errorf("sequence output = %q, want %q", got, want)
	}
	if got, want := runYAMLScalarCommand(t, "yaml", "multiget", "--file", file, "value", "--json"), `{"value":"0x1F"}`+"\n"; got != want {
		t.Errorf("multiget output = %q, want %q", got, want)
	}
	dryRun := runYAMLScalarCommand(t, "yaml", "set", "--file", file, "value", "2", "--dry-run", "--json")
	var preview struct {
		Changes []struct {
			OldValue interface{} `json:"old_value"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(dryRun), &preview); err != nil {
		t.Fatalf("dry-run output is not JSON: %v\n%s", err, dryRun)
	}
	if len(preview.Changes) != 1 || preview.Changes[0].OldValue != "0x1F" {
		t.Errorf("dry-run old value = %#v, want 0x1F", preview.Changes)
	}
}

// Defends the AST conversion guards themselves: document unwrapping must keep
// working and an unsupported node must fail loudly instead of returning nil.
func TestYAMLASTValueDocumentAndUnsupportedNode(t *testing.T) {
	file, err := parser.ParseBytes([]byte("value: 0x1F\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := yamlASTValue(file.Docs[0])
	if err != nil {
		t.Fatal(err)
	}
	// The value is the marked yamlOnlyNumber, not the plain string it used
	// to be: the write path needs the mark to keep 0x1F a number, while
	// reads still print the bare spelling.
	want := map[string]interface{}{"value": yamlOnlyNumber("0x1F")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("document value = %#v, want %#v", got, want)
	}
	if _, err := yamlASTValue(&ast.CommentGroupNode{}); err == nil {
		t.Error("unsupported node returned no error")
	}
}

func TestYAMLASTValueRejectsInvalidReferences(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "unknown alias", content: "value: *missing\n"},
		{name: "scalar merge", content: "derived:\n  <<: 1\n"},
		{name: "scalar in merge sequence", content: "derived:\n  <<: [1]\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.content), 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := yamlASTValue(file.Docs[0]); err == nil {
				t.Error("invalid reference returned no error")
			}
		})
	}
}

func strconvQuote(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// Defends TOON's key encoding: the scalar-number path must not bypass the
// encoder and emit a key containing TOON punctuation as raw text.
func TestYAMLGetTOONQuotesKeys(t *testing.T) {
	for _, key := range []string{"a: b", "a, b"} {
		t.Run(key, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), strconvQuote(key)+": 1.0\n")
			cases := []struct {
				name  string
				flags []string
				want  string
			}{
				{name: "TOON", want: "key: " + strconvQuote(key) + "\nvalue: 1.0\n"},
				{name: "JSON", flags: []string{"--json"}, want: `{"key":` + strconvQuote(key) + `,"value":1.0}` + "\n"},
				{name: "plain", flags: []string{"--plain"}, want: key + ": 1.0\n"},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					if got := runYAMLScalarCommand(t, append([]string{"yaml", "get", "--file", file, key}, tc.flags...)...); got != tc.want {
						t.Errorf("output = %q, want %q", got, tc.want)
					}
				})
			}
		})
	}
}

// Defends source spellings at every depth: TOON must not normalize nested
// json.Number values through float64 while JSON retains their spelling.
func TestYAMLGetTOONNestedNumberSpellings(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), "x:\n  a: 1.0\n  b: [1.0, 2.0]\n")
	got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "x")
	want := "key: x\nvalue:\n  a: 1.0\n  b[2]: 1.0,2.0\n"
	if got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

// Defends tag application without re-decoding the subtree: a tagged literal
// keeps its chomping and a tagged mapping keeps its nested number spellings.
func TestYAMLGetTaggedBlockAndMappingTOON(t *testing.T) {
	t.Run("block", func(t *testing.T) {
		file := createTestYAML(t, t.TempDir(), "value: !!str |\n  hi\n")
		if got, want := runYAMLScalar(t, file, "--json"), `{"key":"value","value":"hi\n"}`+"\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})
	t.Run("mapping", func(t *testing.T) {
		file := createTestYAML(t, t.TempDir(), "value: !!map {a: 1.0}\n")
		if got, want := runYAMLScalar(t, file), "key: value\nvalue:\n  a: 1.0\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})
}

// Defends the tags the dispatcher does not special-case. The typed decoder
// this reader replaced accepted !!float, !!binary and !!timestamp, and left a
// custom tag's value unwrapped; the release-gate audit found the dispatcher
// refusing all of them ("unsupported YAML tag !!float"), which rejects valid
// YAML on every reader: get, multiget, dry runs and the write fallbacks.
// !!binary decodes to bytes (JSON quotes them as base64), an unpadded
// !!binary still decodes, and garbage in any of the three is an error rather
// than a silently zero value.
func TestYAMLGetRemainingStandardTags(t *testing.T) {
	cases := []struct {
		name     string
		spelling string
		want     string
	}{
		{name: "binary without padding", spelling: "!!binary aGVsbG8", want: `"aGVsbG8="`},
		{name: "timestamp with time", spelling: "!!timestamp 2001-12-14T21:59:43.10-05:00", want: `"2001-12-14T21:59:43.1-05:00"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+tc.spelling+"\n")
			got := runYAMLScalar(t, file, "--json")
			want := `{"key":"value","value":` + tc.want + "}\n"
			if got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
}

// Defends the tag decoders against false successes: an invalid !!float,
// !!binary or !!timestamp text must be an error, because goccy's own decode
// of the same text yields a zero value with no error and the caller would
// read that as data.
func TestYAMLApplyTagRejectsInvalidStandardTagValues(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "float", content: "value: !!float nope\n"},
		{name: "binary", content: "value: !!binary $$$\n"},
		{name: "timestamp", content: "value: !!timestamp nope\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.content), 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := yamlASTValue(file.Docs[0]); err == nil {
				t.Error("invalid tagged value returned no error")
			}
		})
	}
}

// Defends tagged block scalars: yamlTagScalarText used to fall into its
// generic ScalarNode case for a LiteralNode and return the block indicator
// token ("|"), so `value: !!binary |\n  aGVsbG8=` failed with a base64
// error on YAML the typed decoder decodes to []byte("hello") with no error.
// The same shape under !!float and !!timestamp is valid YAML too.
func TestYAMLGetBlockScalarStandardTags(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "binary", content: "value: !!binary |\n  aGVsbG8=\n", want: `"aGVsbG8="`},
		{name: "binary without padding", content: "value: !!binary |\n  aGVsbG8\n", want: `"aGVsbG8="`},
		{name: "float", content: "value: !!float |\n  1.0\n", want: "1"},
		{name: "timestamp", content: "value: !!timestamp |\n  2001-12-14\n", want: `"2001-12-14T00:00:00Z"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			got := runYAMLScalar(t, file, "--json")
			want := `{"key":"value","value":` + tc.want + "}\n"
			if got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
}

// Defends the zero timestamp: 0001-01-01 is a valid timestamp that parses to
// Go's zero time, which yamlDecodeTimestamp used to mistake for a parse
// failure and reject with exit 1.
func TestYAMLGetZeroTimestamp(t *testing.T) {
	file := createTestYAML(t, t.TempDir(), "value: !!timestamp 0001-01-01\n")
	got := runYAMLScalar(t, file, "--json")
	want := `{"key":"value","value":"0001-01-01T00:00:00Z"}` + "\n"
	if got != want {
		t.Errorf("output = %q, want %q; a valid zero timestamp was rejected", got, want)
	}
}

// Defends the unwrapping default: a custom tag on a container or a literal
// returns the value the traversal already decoded, never an error.
func TestYAMLApplyTagUnwrapsCustomTags(t *testing.T) {
	mapping := map[string]interface{}{"a": json.Number("1.0")}
	for _, tag := range []string{"!Foo", "!!python/none", "!!value"} {
		t.Run(tag, func(t *testing.T) {
			got, err := yamlApplyTag(tag, &ast.TagNode{Value: &ast.MappingNode{}}, mapping)
			if err != nil {
				t.Fatalf("custom tag %s was refused: %v", tag, err)
			}
			if !reflect.DeepEqual(got, mapping) {
				t.Errorf("custom tag %s returned %#v, want the unwrapped value %#v", tag, got, mapping)
			}
		})
	}
}

// Defends the TOON integer boundary at every magnitude: README says a YAML
// value whose digit string is above 2^53 prints in TOON as a quoted string
// holding every digit. uint64 max was quoted while uint64 max + 1 was not
// (both machine parses fail there and the old helper took that as "safe").
// The cases beyond int64 and uint64 must stay quoted — and must not lose
// their digits to the encoder's float64 path — including nested values.
func TestYAMLGetTOONQuotesIntegersBeyondMachineRange(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		want  string
	}{
		{name: "uint64 max", value: "18446744073709551615", want: `"18446744073709551615"`},
		{name: "uint64 max plus one", value: "18446744073709551616", want: `"18446744073709551616"`},
		{name: "int64 min minus one", value: "-9223372036854775809", want: `"-9223372036854775809"`},
		{name: "far above uint64", value: "170141183460469231731687303715884105727", want: `"170141183460469231731687303715884105727"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+tc.value+"\n")
			if got := runYAMLScalar(t, file); got != "key: value\nvalue: "+tc.want+"\n" {
				t.Errorf("TOON output = %q, want value %s quoted with every digit", got, tc.want)
			}
		})
	}
	t.Run("nested", func(t *testing.T) {
		file := createTestYAML(t, t.TempDir(), "x:\n  a: 18446744073709551616\n")
		got := runYAMLScalarCommand(t, "yaml", "get", "--file", file, "x")
		if want := "key: x\nvalue:\n  a: \"18446744073709551616\"\n"; got != want {
			t.Errorf("nested TOON output = %q, want %q", got, want)
		}
	})
}

// Defends the remaining conversion error guards, including a tag whose scalar
// cannot have the requested type and aliases that fail inside nested values.
func TestYAMLASTValueNestedErrorPaths(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "invalid tagged integer", content: "value: !!int \"nope\"\n"},
		{name: "invalid tagged boolean", content: "value: !!bool \"nope\"\n"},
		{name: "invalid tagged null", content: "value: !!null \"nope\"\n"},
		{name: "merge alias error", content: "derived:\n  <<: *missing\n"},
		{name: "sequence alias error", content: "value: [*missing]\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.content), 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := yamlASTValue(file.Docs[0]); err == nil {
				t.Error("invalid nested value returned no error")
			}
		})
	}
}

// Defends raw-number placeholders against collisions with user data in every
// container shape. A collision must change the prefix, never the user's text.
func TestYAMLGetTOONNumberPlaceholderCollisions(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "string value",
			content: "value: \"llm-data-yaml-number:0\"\nn: 1.0\n",
			want:    "key: value\nvalue: \"llm-data-yaml-number:0\"\n",
		},
		{
			name:    "mapping key",
			content: "value:\n  \"llm-data-yaml-number:key\": 1.0\n",
			want:    "key: value\nvalue:\n  \"llm-data-yaml-number:key\": 1.0\n",
		},
		{
			name:    "sequence value",
			content: "value: [\"llm-data-yaml-number:0\", 1.0]\n",
			want:    "key: value\nvalue[2]: \"llm-data-yaml-number:0\",1.0\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), tc.content)
			if got := runYAMLScalar(t, file); got != tc.want {
				t.Errorf("output = %q, want %q", got, tc.want)
			}
		})
	}
}

// Defends tag shape guards that the parser can reject before yamlASTValue sees
// them. Direct conversion tests ensure those guards cannot silently return a
// successfully zero value if an AST is constructed differently.
func TestYAMLApplyTagRejectsWrongShapes(t *testing.T) {
	for _, tag := range []string{"!!str", "!!int", "!!bool", "!!null"} {
		t.Run(tag, func(t *testing.T) {
			node := &ast.TagNode{Value: &ast.MappingNode{}}
			if _, err := yamlApplyTag(tag, node, map[string]interface{}{}); err == nil {
				t.Error("non-scalar tag value returned no error")
			}
		})
	}
	if _, err := yamlApplyTag("!!map", &ast.TagNode{}, []interface{}{}); err == nil {
		t.Error("!!map accepted a sequence")
	}
	if _, err := yamlApplyTag("!!seq", &ast.TagNode{}, map[string]interface{}{}); err == nil {
		t.Error("!!seq accepted a mapping")
	}
}

// Defends a silent wrong answer found reviewing the v2.2.0 gate: !!int went
// through goccy's decode into an int64, which accepts an out-of-range or
// fractional value through a float conversion, so !!int 18446744073709551616
// printed -9223372036854775808 and !!int 3.7 printed 3, both with exit 0.
// A tagged integer of any size keeps every digit, as an untagged one does,
// spellings goccy already read as an exact integer (08, 1e3) still read,
// and a value that is not an integer is refused.
// Defends explicit tags against null and empty content becoming a successful
// zero value: !!bool ~ and !!float "" must be refused, while an empty !!str is
// the empty string rather than the four letters of a YAML null token.
func TestYAMLGetRejectsEmptyBoolAndFloatTags(t *testing.T) {
	for _, tc := range []struct {
		tag      string
		spelling string
	}{
		{"!!bool", "~"},
		{"!!bool", "null"},
		{"!!bool", `""`},
		{"!!bool", ""},
		{"!!float", "~"},
		{"!!float", "null"},
		{"!!float", `""`},
		{"!!float", ""},
	} {
		t.Run(tc.tag+" "+tc.spelling, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+tc.tag+" "+tc.spelling)
			code, stdout, _ := runCLI(t, "yaml", "get", "--file", file, "value", "--json")
			if code != 1 || !strings.Contains(stdout, "invalid "+tc.tag+" value") {
				t.Errorf("exit %d stdout=%q, want an invalid %s refusal", code, stdout, tc.tag)
			}
		})
	}

	file := createTestYAML(t, t.TempDir(), "value: !!str")
	got := runYAMLScalar(t, file, "--json")
	if want := `{"key":"value","value":""}` + "\n"; got != want {
		t.Errorf("empty !!str output = %q, want %q", got, want)
	}
}

// Defends TOON dry-run previews against the generic AXI number projection:
// old values must keep the same digits and decimal spelling as yaml get, for
// both set and multiset, rather than rounding a large integer through float64.
func TestYAMLDryRunTOONKeepsOldNumberSpellings(t *testing.T) {
	const large = "12345678901234567890123"
	file := createTestYAML(t, t.TempDir(), "a: 1.0\nb: "+large+"\n")
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{args: []string{"yaml", "set", "--file", file, "a", "2", "--dry-run"}, want: []string{"1.0"}},
		{args: []string{"yaml", "set", "--file", file, "b", "2", "--dry-run"}, want: []string{large}},
		{args: []string{"yaml", "multiset", "--file", file, "a", "2", "b", "2", "--dry-run"}, want: []string{"1.0", large}},
	} {
		got := runYAMLScalarCommand(t, tc.args...)
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%v: TOON preview lost old value %s: %q", tc.args, want, got)
			}
		}
		if strings.Contains(got, "12345678901234568000000") {
			t.Errorf("%v: TOON preview rounded the large old integer: %q", tc.args, got)
		}
	}
}

func TestYAMLGetIntTagIsExactOrRefused(t *testing.T) {
	for _, tc := range []struct {
		spelling string
		want     string
	}{
		{spelling: "!!int 9223372036854775807", want: "9223372036854775807"},
		{spelling: "!!int 18446744073709551615", want: "18446744073709551615"},
		{spelling: "!!int 18446744073709551616", want: "18446744073709551616"},
		{spelling: "!!int -9223372036854775809", want: "-9223372036854775809"},
		{spelling: "!!int 0x10000000000000000", want: "18446744073709551616"},
		{spelling: "!!int 0x1F", want: "31"},
		{spelling: "!!int 0o17", want: "15"},
		{spelling: "!!int 017", want: "15"},
		{spelling: "!!int 0b101", want: "5"},
		{spelling: "!!int 1_000", want: "1000"},
		{spelling: "!!int +5", want: "5"},
		{spelling: "!!int -0x10", want: "-16"},
		{spelling: "!!int 08", want: "8"},
		{spelling: "!!int 1e3", want: "1000"},
		{spelling: "!!int 1e19", want: "10000000000000000000"},
		{spelling: "!!int 1e20", want: "100000000000000000000"},
	} {
		t.Run(tc.spelling, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+tc.spelling+"\n")
			got := runYAMLScalar(t, file, "--json")
			if want := `{"key":"value","value":` + tc.want + "}\n"; got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
	for _, spelling := range []string{"!!int 3.7", "!!int 1.5e0", "!!int .inf", "!!int 0x", "!!int 4/2", "!!int 0b2", "!!int --5", "!!int +-5"} {
		t.Run(spelling, func(t *testing.T) {
			file := createTestYAML(t, t.TempDir(), "value: "+spelling+"\n")
			code, stdout, _ := runCLI(t, "yaml", "get", "--file", file, "value", "--json")
			if code != 1 || !strings.Contains(stdout, "invalid !!int value") {
				t.Errorf("exit %d stdout=%q, want the !!int refusal", code, stdout)
			}
		})
	}
}
