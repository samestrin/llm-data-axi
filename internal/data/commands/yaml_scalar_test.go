package commands

import (
	"bytes"
	"strings"
	"testing"
)

// runYAMLScalar drives yaml get through the real root so TOON, --json and
// --plain take the same flag-publication path as the CLI.
func runYAMLScalar(t *testing.T, file string, flags ...string) string {
	t.Helper()
	restoreOutputMode(t)
	root := NewRootCmd()
	root.SetArgs(append([]string{"yaml", "get", "--file", file, "value"}, flags...))
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	if err := root.Execute(); err != nil {
		t.Fatalf("yaml get %v: %v\n%s", flags, err, out.String())
	}
	return out.String()
}

// Defends epic 26's source-spelling contract: typed YAML decoding used to
// print 1.0 as 1, 0x1F as 31, and 0777 as 511. Exact output assertions in all
// three modes turn red if the read path returns the typed value again.
func TestYAMLGetScalarSpellings(t *testing.T) {
	cases := []struct {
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
		{name: "YAML yes", spelling: "yes", toon: "yes", json: `"yes"`, plain: "yes"},
		{name: "YAML no", spelling: "no", toon: "no", json: `"no"`, plain: "no"},
		{name: "null tilde", spelling: "~", toon: "null", json: "null", plain: ""},
		{name: "JSON true", spelling: "true", toon: "true", json: "true", plain: "true"},
		{name: "JSON false", spelling: "false", toon: "false", json: "false", plain: "false"},
		{name: "JSON null", spelling: "null", toon: "null", json: "null", plain: ""},
		{name: "quoted number", spelling: `"1.0"`, toon: `"1.0"`, json: `"1.0"`, plain: "1.0"},
	}

	for _, tc := range cases {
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
	want := "Scalars keep the spelling used in the file; YAML numbers JSON cannot represent (such as 0x1F and 0777) are returned as strings."
	if !strings.Contains(help, want) {
		t.Errorf("yaml get --help does not state the scalar spelling rule %q:\n%s", want, out.String())
	}
}
