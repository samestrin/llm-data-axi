package mcpserver

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// portedTools is the exact set carried over from llm-support by the Phase 2
// port rule: a tool travels only if one of the 46 cadence skills calls it.
// Epic 11.2 T3 removed plan_type, project_components, tier_classifier and
// diff_smell: they moved to cadence (see TestMovedToolsAreNotRegistered).
//
// The list is written out in full rather than derived from GetToolDefinitions,
// because a test that reads its expectation from the thing under test cannot
// catch a tool being dropped.
var portedTools = []string{
	"catfiles", "count", "detect", "discover_tests",
	"git_changes", "git_context",
	"grep", "highest", "json_query",
	"markdown_codeblocks", "markdown_frontmatter", "markdown_headers", "markdown_section", "markdown_tasks",
	"math", "multiexists", "multigrep",
	"repo_root", "runtime", "stats", "template",
	"tree", "yaml_get", "yaml_multiget", "yaml_multiset",
	"yaml_set",
}

func TestGetToolDefinitionsRegistersExactlyThePortedSet(t *testing.T) {
	tools := GetToolDefinitions()

	if len(tools) != len(portedTools) {
		t.Errorf("expected %d tools, got %d", len(portedTools), len(tools))
	}

	got := make([]string, 0, len(tools))
	for _, tool := range tools {
		got = append(got, tool.Name)
	}
	sort.Strings(got)

	want := make([]string, 0, len(portedTools))
	for _, name := range portedTools {
		want = append(want, ToolPrefix+name)
	}
	sort.Strings(want)

	// Reported as two lists rather than a count, because "24 tools, one of them
	// the wrong one" is the failure a count alone reads as a pass.
	wantSet := make(map[string]bool, len(want))
	for _, n := range want {
		wantSet[n] = true
	}
	gotSet := make(map[string]bool, len(got))
	for _, n := range got {
		gotSet[n] = true
	}
	for _, n := range want {
		if !gotSet[n] {
			t.Errorf("missing tool: %s", n)
		}
	}
	for _, n := range got {
		if !wantSet[n] {
			t.Errorf("unexpected tool registered: %s", n)
		}
	}
}

// The four workflow tools moved to cadence (epic 11.2 T3). Each must be
// absent from both the advertised list and the dispatch registry: a tool
// advertised after the move invites a call that cannot work, and a registry
// entry with no tool is unreachable dead wiring.
func TestMovedToolsAreNotRegistered(t *testing.T) {
	for _, name := range []string{"plan_type", "project_components", "tier_classifier", "diff_smell"} {
		if _, ok := commandRegistry[name]; ok {
			t.Errorf("commandRegistry still has %s", name)
		}
		for _, tool := range GetToolDefinitions() {
			if tool.Name == ToolPrefix+name {
				t.Errorf("GetToolDefinitions still advertises %s%s", ToolPrefix, name)
			}
		}
	}
}

func TestEveryToolNameCarriesThePrefix(t *testing.T) {
	for _, tool := range GetToolDefinitions() {
		if len(tool.Name) < len(ToolPrefix) || tool.Name[:len(ToolPrefix)] != ToolPrefix {
			t.Errorf("tool %q does not start with %q", tool.Name, ToolPrefix)
		}
	}
}

func TestEveryToolSchemaIsAValidObjectSchema(t *testing.T) {
	for _, tool := range GetToolDefinitions() {
		var schema map[string]interface{}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Errorf("tool %s has an invalid JSON schema: %v", tool.Name, err)
			continue
		}
		if schemaType, ok := schema["type"].(string); !ok || schemaType != "object" {
			t.Errorf("tool %s schema should declare type: object", tool.Name)
		}
	}
}

func TestEveryToolHasAUsefulDescription(t *testing.T) {
	for _, tool := range GetToolDefinitions() {
		if len(tool.Description) < 10 {
			t.Errorf("tool %s has a too-short description: %q", tool.Name, tool.Description)
		}
	}
}

// Defends the MCP math contract against advertising variables or functions the
// CLI refuses: clients must see the complete arithmetic-only helper set.
func TestMathDescriptionMatchesSupportedExpressions(t *testing.T) {
	const want = "Evaluate mathematical expressions safely. Supports numbers, + - * / % ** (power), and abs, round, min, max, floor, ceil, sqrt, pow. Variables and other functions are not supported."
	for _, tool := range GetToolDefinitions() {
		if tool.Name == ToolPrefix+"math" {
			if tool.Description != want {
				t.Errorf("math description = %q, want %q", tool.Description, want)
			}
			return
		}
	}
	t.Fatal("no math tool")
}

// Defends the path resolution contract advertised to MCP clients: the server
// runs the CLI without changing its working directory, so relative paths are
// based there rather than in the client's workspace or the CLI binary's folder.
// A tool takes a path when its input schema has a `path`, `paths` or `file`
// property. Every path-taking tool must state the base (epic 17); a tool with
// no path input must NOT state it (epic 21 T4) — the sentence on `math` or
// `runtime` advertises path handling those tools do not have.
func TestEveryToolDescriptionStatesRelativePathBase(t *testing.T) {
	const want = "Relative paths are resolved from the MCP server's working directory."
	for _, tool := range GetToolDefinitions() {
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Errorf("tool %s: failed to parse schema: %v", tool.Name, err)
			continue
		}
		takesPath := false
		for _, prop := range []string{"path", "paths", "file"} {
			if _, ok := schema.Properties[prop]; ok {
				takesPath = true
				break
			}
		}
		hasSentence := strings.Contains(tool.Description, want)
		if takesPath && !hasSentence {
			t.Errorf("tool %s takes a path but its description does not state the relative-path base: %q", tool.Name, tool.Description)
		}
		if !takesPath && hasSentence {
			t.Errorf("tool %s takes no path input but its description states the relative-path base: %q", tool.Name, tool.Description)
		}
	}
}

func TestToolSchemaRequiredFields(t *testing.T) {
	requiredFields := map[string][]string{
		ToolPrefix + "grep":          {"pattern", "paths"},
		ToolPrefix + "multiexists":   {"paths"},
		ToolPrefix + "template":      {"file"},
		ToolPrefix + "multigrep":     {"keywords"},
		ToolPrefix + "count":         {"mode", "path"},
		ToolPrefix + "yaml_get":      {"file", "key"},
		ToolPrefix + "yaml_set":      {"file", "key", "value"},
		ToolPrefix + "yaml_multiget": {"file"},
		ToolPrefix + "yaml_multiset": {"file", "pairs"},

		ToolPrefix + "markdown_headers":     {"file"},
		ToolPrefix + "markdown_section":     {"file", "title"},
		ToolPrefix + "markdown_frontmatter": {"file"},
		ToolPrefix + "markdown_tasks":       {"file"},
		ToolPrefix + "markdown_codeblocks":  {"file"},
		ToolPrefix + "json_query":           {"file", "path"},
	}

	seen := make(map[string]bool)
	for _, tool := range GetToolDefinitions() {
		expected, hasRequired := requiredFields[tool.Name]
		if !hasRequired {
			continue
		}
		seen[tool.Name] = true

		var schema map[string]interface{}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Errorf("tool %s: failed to parse schema: %v", tool.Name, err)
			continue
		}

		required, ok := schema["required"].([]interface{})
		if !ok {
			t.Errorf("tool %s: missing 'required' array in schema", tool.Name)
			continue
		}

		requiredStrs := make(map[string]bool, len(required))
		for _, r := range required {
			if s, ok := r.(string); ok {
				requiredStrs[s] = true
			}
		}

		for _, exp := range expected {
			if !requiredStrs[exp] {
				t.Errorf("tool %s: missing required field %s", tool.Name, exp)
			}
		}
	}

	// Guards against the table silently naming a tool that is not registered,
	// which would make this whole test vacuous for that row.
	for name := range requiredFields {
		if !seen[name] {
			t.Errorf("requiredFields names %s, which is not registered", name)
		}
	}
}

// Defends the MCP runtime tool naming the precision range the CLI enforces
// (epic 29): a client reading only the schema must not learn of the bound by
// tripping the refusal.
func TestRuntimePrecisionDescriptionNamesTheRange(t *testing.T) {
	for _, tool := range GetToolDefinitions() {
		if tool.Name != ToolPrefix+"runtime" {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatalf("runtime: failed to parse schema: %v", err)
		}
		if got := schema.Properties["precision"].Description; !strings.Contains(got, "0 to 20") {
			t.Errorf("runtime precision description does not name the range 0 to 20: %q", got)
		}
		return
	}
	t.Fatal("no runtime tool")
}
