package mcpserver

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/samestrin/llm-data-axi/v2/internal/data/commands"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type flagParityGap struct {
	Tool string
	Flag string
	Kind string
}

const (
	gapMissingSchema  = "missing-schema"
	gapUnknownEmitted = "unknown-emitted"
	gapNoArgv         = "no-argv"
	gapNoGitignore    = "missing-no-gitignore"
	gapUnexpectedGit  = "unexpected-no-gitignore"
)

// pendingGaps is the audited drift that later epic tasks resolve or explicitly
// allow-list. compareFlagParity rejects both new gaps and stale entries here.
var pendingGaps = []flagParityGap{
	{Tool: "catfiles", Flag: "absolute", Kind: gapMissingSchema},
	{Tool: "count", Flag: "checkboxes", Kind: gapMissingSchema},
	{Tool: "count", Flag: "files", Kind: gapMissingSchema},
	{Tool: "count", Flag: "lines", Kind: gapMissingSchema},
	{Tool: "count", Flag: "style", Kind: gapMissingSchema},
	{Tool: "git_context", Flag: "absolute", Kind: gapMissingSchema},
	{Tool: "git_context", Flag: "full", Kind: gapMissingSchema},
	{Tool: "grep", Flag: "absolute", Kind: gapMissingSchema},
	{Tool: "grep", Flag: "full", Kind: gapMissingSchema},
	{Tool: "highest", Flag: "absolute", Kind: gapMissingSchema},
	{Tool: "multiexists", Flag: "no-fail", Kind: gapMissingSchema},
	{Tool: "multigrep", Flag: "absolute", Kind: gapMissingSchema},
	{Tool: "multigrep", Flag: "definitions", Kind: gapMissingSchema},
	{Tool: "multigrep", Flag: "definitions-only", Kind: gapUnknownEmitted},
	{Tool: "multigrep", Flag: "full", Kind: gapMissingSchema},
	{Tool: "multigrep", Flag: "no-exclude", Kind: gapMissingSchema},
	{Tool: "stats", Flag: "absolute", Kind: gapMissingSchema},
	{Tool: "template", Flag: "data", Kind: gapMissingSchema},
	{Tool: "template", Flag: "env", Kind: gapMissingSchema},
	{Tool: "template", Flag: "output", Kind: gapMissingSchema},
	{Tool: "template", Flag: "strict", Kind: gapMissingSchema},
	{Tool: "template", Flag: "strip", Kind: gapMissingSchema},
	{Tool: "tree", Flag: "absolute", Kind: gapMissingSchema},
	{Tool: "yaml_multiget", Flag: "separator", Kind: gapMissingSchema},
}

type parityToolFlag struct {
	Tool string
	Flag string
}

var allowListedFlags = map[parityToolFlag]string{
	{Tool: "template", Flag: "literal-vars"}: "the server always sends this to keep @-prefixed values literal",
}

var positionalProperties = map[parityToolFlag]bool{
	{Tool: "grep", Flag: "pattern"}:              true,
	{Tool: "grep", Flag: "paths"}:                true,
	{Tool: "multiexists", Flag: "paths"}:         true,
	{Tool: "template", Flag: "file"}:             true,
	{Tool: "yaml_get", Flag: "key"}:              true,
	{Tool: "yaml_set", Flag: "key"}:              true,
	{Tool: "yaml_set", Flag: "value"}:            true,
	{Tool: "yaml_multiget", Flag: "keys"}:        true,
	{Tool: "yaml_multiset", Flag: "pairs"}:       true,
	{Tool: "markdown_headers", Flag: "file"}:     true,
	{Tool: "markdown_section", Flag: "file"}:     true,
	{Tool: "markdown_section", Flag: "title"}:    true,
	{Tool: "markdown_frontmatter", Flag: "file"}: true,
	{Tool: "markdown_tasks", Flag: "file"}:       true,
	{Tool: "markdown_codeblocks", Flag: "file"}:  true,
	{Tool: "json_query", Flag: "file"}:           true,
	{Tool: "json_query", Flag: "path"}:           true,
	{Tool: "catfiles", Flag: "paths"}:            true,
	{Tool: "math", Flag: "expression"}:           true,
}

var serverOwnedFlags = map[string]bool{
	"json": true, "min": true, "plain": true, "axi": true,
}

var noGitignoreTools = map[string]bool{
	"grep": true, "multigrep": true, "catfiles": true, "tree": true,
	"stats": true, "count": true, "discover_tests": true, "detect": true,
	"highest": true,
}

var absoluteTools = map[string]bool{
	"tree": true, "stats": true, "multigrep": true, "grep": true,
	"catfiles": true, "highest": true, "git_context": true,
}

// Defends epic 41 T1: MCP schemas and builders must stay in parity with the
// actual Cobra command tree in both directions, including inherited flags.
func TestMCPFlagParity(t *testing.T) {
	actual := collectFlagParityGaps(t)
	for _, problem := range compareFlagParity(actual, pendingGaps) {
		t.Error(problem)
	}
}

// Defends the guard itself: a known-good control must draw nothing, while new,
// stale, no-argv and no_gitignore gaps must each produce their own diagnostic.
func TestCompareFlagParity(t *testing.T) {
	missing := flagParityGap{Tool: "grep", Flag: "full", Kind: gapMissingSchema}
	noArgv := flagParityGap{Tool: "tree", Flag: "sizes", Kind: gapNoArgv}
	missingGitignore := flagParityGap{Tool: "grep", Flag: "no-gitignore", Kind: gapNoGitignore}
	unexpectedGitignore := flagParityGap{Tool: "math", Flag: "no-gitignore", Kind: gapUnexpectedGit}
	tests := []struct {
		name    string
		actual  []flagParityGap
		pending []flagParityGap
		want    string
	}{
		{name: "known good control", actual: []flagParityGap{missing}, pending: []flagParityGap{missing}},
		{name: "new gap", actual: []flagParityGap{missing}, want: "grep --full: CLI flag is neither exposed by the schema nor allow-listed with a reason"},
		{name: "stale gap", pending: []flagParityGap{missing}, want: "grep --full (missing-schema): pending gap is resolved; remove it from pendingGaps"},
		{name: "no argv", actual: []flagParityGap{noArgv}, want: "tree sizes: schema property produces no argv"},
		{name: "required no_gitignore", actual: []flagParityGap{missingGitignore}, want: "grep --no-gitignore: schema must expose no_gitignore on this tool"},
		{name: "unexpected no_gitignore", actual: []flagParityGap{unexpectedGitignore}, want: "math --no-gitignore: no_gitignore must be absent on this tool"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			problems := compareFlagParity(test.actual, test.pending)
			if test.want == "" {
				if len(problems) != 0 {
					t.Fatalf("compareFlagParity() = %q, want no problems", problems)
				}
				return
			}
			if len(problems) != 1 || problems[0] != test.want {
				t.Fatalf("compareFlagParity() = %q, want exactly %q", problems, test.want)
			}
		})
	}
}

// Defends the collector's no-argv branch: ignoring one schema property must
// produce a gap even when the real CLI and every other tool remain unchanged.
func TestMCPFlagParityDetectsNoArgv(t *testing.T) {
	original := commandRegistry["tree"]
	commandRegistry["tree"] = func(args map[string]interface{}) []string {
		withoutSizes := cloneParityArgs(args)
		delete(withoutSizes, "sizes")
		return original(withoutSizes)
	}
	t.Cleanup(func() { commandRegistry["tree"] = original })

	gaps := collectFlagParityGapsFromTools(t, []ToolDefinition{parityToolDefinition(t, "tree")})
	want := flagParityGap{Tool: "tree", Flag: "sizes", Kind: gapNoArgv}
	if !slices.Contains(gaps, want) {
		t.Fatalf("collect gaps = %v, want no-argv gap %v", gaps, want)
	}
}

// Defends both inherited no_gitignore rules with synthetic schemas: removing
// it from a follower and adding it elsewhere must each be rejected.
func TestMCPFlagParityDetectsNoGitignoreDrift(t *testing.T) {
	tests := []struct {
		name     string
		tool     string
		present  bool
		expected flagParityGap
	}{
		{
			name:     "missing from required tool",
			tool:     "grep",
			expected: flagParityGap{Tool: "grep", Flag: "no-gitignore", Kind: gapNoGitignore},
		},
		{
			name:     "present on other tool",
			tool:     "math",
			present:  true,
			expected: flagParityGap{Tool: "math", Flag: "no-gitignore", Kind: gapUnexpectedGit},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tool := parityToolDefinition(t, test.tool)
			var schema paritySchema
			if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
				t.Fatal(err)
			}
			if test.present {
				schema.Properties["no_gitignore"] = json.RawMessage(`{"type":"boolean"}`)
			} else {
				delete(schema.Properties, "no_gitignore")
			}
			raw, err := json.Marshal(schema)
			if err != nil {
				t.Fatal(err)
			}
			tool.InputSchema = raw

			gaps := collectFlagParityGapsFromTools(t, []ToolDefinition{tool})
			if !slices.Contains(gaps, test.expected) {
				t.Fatalf("collect gaps = %v, want no_gitignore gap %v", gaps, test.expected)
			}
		})
	}
}

// Defends the allow-list lookup: template's forced --literal-vars is safe only
// because a non-empty reason is registered, and must not become a parity gap.
func TestMCPFlagParityUsesAllowList(t *testing.T) {
	key := parityToolFlag{Tool: "template", Flag: "literal-vars"}
	if allowListedFlags[key] == "" {
		t.Fatal("template --literal-vars has no allow-list reason")
	}
	gaps := collectFlagParityGapsFromTools(t, []ToolDefinition{parityToolDefinition(t, "template")})
	unexpected := flagParityGap{Tool: key.Tool, Flag: key.Flag, Kind: gapMissingSchema}
	if slices.Contains(gaps, unexpected) {
		t.Fatalf("allow-listed flag was reported as missing from the schema: %v", unexpected)
	}
}

func parityToolDefinition(t *testing.T, name string) ToolDefinition {
	t.Helper()
	for _, tool := range GetToolDefinitions() {
		if tool.Name == ToolPrefix+name {
			return tool
		}
	}
	t.Fatalf("tool %s is not registered", name)
	return ToolDefinition{}
}

// compareFlagParity is pure so a known-good control and a deliberately broken
// copy of the parity data can exercise the guard without changing the CLI.
func compareFlagParity(actual, pending []flagParityGap) []string {
	actualSet := make(map[flagParityGap]bool, len(actual))
	pendingSet := make(map[flagParityGap]bool, len(pending))
	for _, gap := range actual {
		actualSet[gap] = true
	}
	for _, gap := range pending {
		pendingSet[gap] = true
	}

	var problems []string
	for _, gap := range actual {
		if !pendingSet[gap] {
			problems = append(problems, formatFlagParityGap(gap))
		}
	}
	for _, gap := range pending {
		if !actualSet[gap] {
			problems = append(problems, fmt.Sprintf("%s --%s (%s): pending gap is resolved; remove it from pendingGaps", gap.Tool, gap.Flag, gap.Kind))
		}
	}
	sort.Strings(problems)
	return problems
}

func formatFlagParityGap(gap flagParityGap) string {
	switch gap.Kind {
	case gapMissingSchema:
		return fmt.Sprintf("%s --%s: CLI flag is neither exposed by the schema nor allow-listed with a reason", gap.Tool, gap.Flag)
	case gapUnknownEmitted:
		return fmt.Sprintf("%s --%s: builder emits a flag the command does not define", gap.Tool, gap.Flag)
	case gapNoArgv:
		return fmt.Sprintf("%s %s: schema property produces no argv", gap.Tool, gap.Flag)
	case gapNoGitignore:
		return fmt.Sprintf("%s --no-gitignore: schema must expose no_gitignore on this tool", gap.Tool)
	case gapUnexpectedGit:
		return fmt.Sprintf("%s --no-gitignore: no_gitignore must be absent on this tool", gap.Tool)
	default:
		return fmt.Sprintf("%s --%s: %s", gap.Tool, gap.Flag, gap.Kind)
	}
}

type paritySchema struct {
	Properties map[string]json.RawMessage `json:"properties"`
	Required   []string                   `json:"required"`
}

type parityProperty struct {
	Type string `json:"type"`
}

func collectFlagParityGaps(t *testing.T) []flagParityGap {
	t.Helper()
	return collectFlagParityGapsFromTools(t, GetToolDefinitions())
}

func collectFlagParityGapsFromTools(t *testing.T, tools []ToolDefinition) []flagParityGap {
	t.Helper()
	root := commands.NewRootCmd()
	gapSet := make(map[flagParityGap]bool)
	add := func(tool, flag, kind string) {
		gapSet[flagParityGap{Tool: tool, Flag: flag, Kind: kind}] = true
	}

	for _, tool := range tools {
		name := strings.TrimPrefix(tool.Name, ToolPrefix)
		var schema paritySchema
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatalf("%s: invalid input schema: %v", name, err)
		}
		if len(schema.Properties) == 0 {
			t.Fatalf("%s: schema has no properties", name)
		}

		baselineArgs := make(map[string]interface{}, len(schema.Required))
		for _, required := range schema.Required {
			if _, ok := schema.Properties[required]; !ok {
				t.Fatalf("%s: required property %q is not in properties", name, required)
			}
			baselineArgs[required] = parityProbeValue(t, name, required, schema.Properties[required])
		}
		baseline := buildParityArgs(t, name, baselineArgs)
		cmd := resolveParityCommand(t, root, name, baseline)
		flags := parityCommandFlags(cmd)
		for _, option := range parseParityOptions(baseline, flags) {
			if !option.known {
				add(name, option.name, gapUnknownEmitted)
			}
		}

		exposed := make(map[string]bool)
		properties := make([]string, 0, len(schema.Properties))
		for property := range schema.Properties {
			properties = append(properties, property)
		}
		sort.Strings(properties)
		for _, property := range properties {
			controlArgs := cloneParityArgs(baselineArgs)
			delete(controlArgs, property)
			probeArgs := cloneParityArgs(baselineArgs)
			probeArgs[property] = parityProbeValue(t, name, property, schema.Properties[property])
			control := buildParityArgs(t, name, controlArgs)
			probe := buildParityArgs(t, name, probeArgs)
			for _, argv := range [][]string{control, probe} {
				for _, option := range parseParityOptions(argv, flags) {
					if !option.known {
						add(name, option.name, gapUnknownEmitted)
					}
				}
			}
			propertyKey := parityToolFlag{Tool: name, Flag: property}
			if slices.Equal(control, probe) && !positionalProperties[propertyKey] {
				add(name, property, gapNoArgv)
			}
			if positionalProperties[propertyKey] {
				continue
			}
			for _, flag := range changedParityFlags(control, probe, flags) {
				exposed[flag] = true
			}
		}

		for flag := range flags {
			if serverOwnedFlags[flag] || flag == "no-gitignore" || (flag == "absolute" && !absoluteTools[name]) {
				continue
			}
			if exposed[flag] {
				continue
			}
			if reason := allowListedFlags[parityToolFlag{Tool: name, Flag: flag}]; reason != "" {
				continue
			}
			add(name, flag, gapMissingSchema)
		}

		_, hasNoGitignore := schema.Properties["no_gitignore"]
		if noGitignoreTools[name] && !hasNoGitignore {
			add(name, "no-gitignore", gapNoGitignore)
		}
		if !noGitignoreTools[name] && hasNoGitignore {
			add(name, "no-gitignore", gapUnexpectedGit)
		}
	}

	actual := make([]flagParityGap, 0, len(gapSet))
	for gap := range gapSet {
		actual = append(actual, gap)
	}
	sort.Slice(actual, func(i, j int) bool {
		if actual[i].Tool != actual[j].Tool {
			return actual[i].Tool < actual[j].Tool
		}
		if actual[i].Flag != actual[j].Flag {
			return actual[i].Flag < actual[j].Flag
		}
		return actual[i].Kind < actual[j].Kind
	})
	return actual
}

func buildParityArgs(t *testing.T, tool string, args map[string]interface{}) []string {
	t.Helper()
	argv, err := buildArgs(tool, withoutBuilderEncoding(args))
	if err != nil {
		t.Fatalf("%s: buildArgs(%v): %v", tool, args, err)
	}
	return argv
}

func cloneParityArgs(args map[string]interface{}) map[string]interface{} {
	clone := make(map[string]interface{}, len(args)+1)
	for key, value := range args {
		clone[key] = value
	}
	return clone
}

func parityProbeValue(t *testing.T, tool, property string, raw json.RawMessage) interface{} {
	t.Helper()
	var schema parityProperty
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("%s %s: invalid property schema: %v", tool, property, err)
	}
	switch schema.Type {
	case "boolean":
		return property != "include_untracked" && property != "no_fail"
	case "integer":
		return float64(1)
	case "array":
		return []interface{}{"parity-value"}
	case "object":
		return map[string]interface{}{"parity-key": "parity-value"}
	case "string":
		return "parity-value"
	default:
		t.Fatalf("%s %s: unsupported schema type %q", tool, property, schema.Type)
		return nil
	}
}

func resolveParityCommand(t *testing.T, root *cobra.Command, tool string, baseline []string) *cobra.Command {
	t.Helper()
	var words []string
	for _, arg := range baseline {
		if arg == "--" || strings.HasPrefix(arg, "-") {
			break
		}
		words = append(words, arg)
	}
	if len(words) == 0 {
		t.Fatalf("%s: builder emitted no command words: %q", tool, baseline)
	}
	cmd, rest, err := root.Find(words)
	if err != nil || cmd == root || len(rest) != 0 {
		t.Fatalf("%s: cannot resolve command words %q: cmd=%v rest=%q err=%v", tool, words, cmd, rest, err)
	}
	return cmd
}

func parityCommandFlags(cmd *cobra.Command) map[string]*pflag.Flag {
	flags := make(map[string]*pflag.Flag)
	cmd.NonInheritedFlags().VisitAll(func(flag *pflag.Flag) {
		flags[flag.Name] = flag
	})
	cmd.InheritedFlags().VisitAll(func(flag *pflag.Flag) {
		flags[flag.Name] = flag
	})
	return flags
}

type parityOption struct {
	name  string
	value string
	known bool
}

func parseParityOptions(argv []string, flags map[string]*pflag.Flag) []parityOption {
	var options []parityOption
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			continue
		}
		short := strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--")
		raw := strings.TrimLeft(arg, "-")
		name, value, hasValue := strings.Cut(raw, "=")
		flag := lookupParityFlag(flags, name, short)
		option := parityOption{name: name, value: value, known: flag != nil}
		if flag != nil {
			option.name = flag.Name
			if !hasValue && flag.NoOptDefVal == "" && i+1 < len(argv) {
				i++
				option.value = argv[i]
			}
		}
		options = append(options, option)
	}
	return options
}

func lookupParityFlag(flags map[string]*pflag.Flag, name string, short bool) *pflag.Flag {
	if !short {
		return flags[name]
	}
	for _, flag := range flags {
		if flag.Shorthand == name {
			return flag
		}
	}
	return nil
}

func changedParityFlags(control, probe []string, flags map[string]*pflag.Flag) []string {
	counts := make(map[parityOption]int)
	for _, option := range parseParityOptions(control, flags) {
		counts[option]--
	}
	for _, option := range parseParityOptions(probe, flags) {
		counts[option]++
	}
	changed := make(map[string]bool)
	for option, count := range counts {
		if count != 0 {
			changed[option.name] = true
		}
	}
	flagsChanged := make([]string, 0, len(changed))
	for flag := range changed {
		flagsChanged = append(flagsChanged, flag)
	}
	sort.Strings(flagsChanged)
	return flagsChanged
}
