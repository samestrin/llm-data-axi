package mcpserver

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestBuildTreeArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "empty args",
			args: map[string]interface{}{},
			want: []string{"tree"},
		},
		{
			name: "with path",
			args: map[string]interface{}{"path": "/tmp"},
			want: []string{"tree", "--path", "/tmp"},
		},
		{
			name: "with depth",
			args: map[string]interface{}{"depth": float64(3)}, // JSON numbers are float64
			want: []string{"tree", "--depth", "3"},
		},
		{
			name: "with all options",
			args: map[string]interface{}{
				"path":         "/home",
				"depth":        float64(5),
				"sizes":        true,
				"no_gitignore": true,
			},
			want: []string{"tree", "--path", "/home", "--depth", "5", "--sizes", "--no-gitignore"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildTreeArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildTreeArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildGrepArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic search",
			args: map[string]interface{}{
				"pattern": "TODO",
				"paths":   []interface{}{"src"},
			},
			want: []string{"grep", "--", "TODO", "src"},
		},
		{
			name: "with flags",
			args: map[string]interface{}{
				"pattern":      "error",
				"paths":        []interface{}{".", "lib"},
				"ignore_case":  true,
				"line_numbers": true,
			},
			want: []string{"grep", "-i", "-n", "--", "error", ".", "lib"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildGrepArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildGrepArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildMultiexistsArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic (defaults to json+min)",
			args: map[string]interface{}{
				"paths":   []interface{}{"file1.txt", "dir/file2.txt"},
				"verbose": true,
			},
			want: []string{"multiexists", "--verbose", "--no-fail", "--json", "--min", "--", "file1.txt", "dir/file2.txt"},
		},
		{
			name: "with json+min disabled",
			args: map[string]interface{}{
				"paths": []interface{}{"file.txt"},
				"json":  false,
				"min":   false,
			},
			want: []string{"multiexists", "--no-fail", "--", "file.txt"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildMultiexistsArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildMultiexistsArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

// Defends epic 39: the CLI refuses --path with --paths, so the builder must
// never send both. paths still wins over path, as it always has for MCP
// callers, and a paths array with no string entries sends no --paths, so
// path is still sent rather than the call falling back to ".".
func TestBuildHighestArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "path alone",
			args: map[string]interface{}{"path": "plans"},
			want: []string{"highest", "--path", "plans", "--json", "--min"},
		},
		{
			name: "paths alone",
			args: map[string]interface{}{"paths": []interface{}{"a", "b"}},
			want: []string{"highest", "--paths", "a,b", "--json", "--min"},
		},
		{
			name: "paths wins over path",
			args: map[string]interface{}{"path": "plans", "paths": []interface{}{"a", "b"}},
			want: []string{"highest", "--paths", "a,b", "--json", "--min"},
		},
		{
			name: "empty paths keeps path",
			args: map[string]interface{}{"path": "plans", "paths": []interface{}{}},
			want: []string{"highest", "--path", "plans", "--json", "--min"},
		},
		{
			name: "paths with no strings keeps path",
			args: map[string]interface{}{"path": "plans", "paths": []interface{}{1, true}},
			want: []string{"highest", "--path", "plans", "--json", "--min"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildHighestArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildHighestArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildCountArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic (defaults to json+min)",
			args: map[string]interface{}{
				"mode":      "checkboxes",
				"path":      "README.md",
				"recursive": true,
			},
			want: []string{"count", "--mode", "checkboxes", "--path", "README.md", "--recursive", "--json", "--min"},
		},
		{
			name: "with json+min disabled",
			args: map[string]interface{}{
				"mode": "lines",
				"path": "file.txt",
				"json": false,
				"min":  false,
			},
			want: []string{"count", "--mode", "lines", "--path", "file.txt"},
		},
		// The pattern is forwarded on every call, not just in files mode: the
		// CLI's files-mode-only validation turns the combination into a usage
		// error naming --pattern, which the caller can act on. Dropping it
		// here would answer a pattern the caller sent with a successful line
		// count that ignored it.
		{
			name: "pattern forwarded outside files mode",
			args: map[string]interface{}{
				"mode":    "lines",
				"path":    "file.txt",
				"pattern": "*.go",
			},
			want: []string{"count", "--mode", "lines", "--path", "file.txt", "--pattern", "*.go", "--json", "--min"},
		},
		{
			name: "pattern kept in files mode",
			args: map[string]interface{}{
				"mode":    "files",
				"path":    "src",
				"pattern": "*.go",
			},
			want: []string{"count", "--mode", "files", "--path", "src", "--pattern", "*.go", "--json", "--min"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildCountArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildCountArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildMultigrepArgs(t *testing.T) {
	args := map[string]interface{}{
		"keywords":         "foo,bar,baz",
		"path":             "src",
		"extensions":       "ts,tsx",
		"max_per_keyword":  float64(10),
		"definitions_only": true,
		"json":             true,
	}

	got := buildMultigrepArgs(args)

	// Check key elements exist
	expected := []string{"multigrep", "--keywords", "foo,bar,baz", "--path", "src"}
	for i, exp := range expected {
		if got[i] != exp {
			t.Errorf("buildMultigrepArgs()[%d] = %v, want %v", i, got[i], exp)
		}
	}

	// Check flags
	hasDefinitionsOnly := false
	hasJSON := false
	for _, arg := range got {
		if arg == "--definitions-only" {
			hasDefinitionsOnly = true
		}
		if arg == "--json" {
			hasJSON = true
		}
	}
	if !hasDefinitionsOnly {
		t.Error("Expected --definitions-only flag")
	}
	if !hasJSON {
		t.Error("Expected --json flag")
	}
}

func TestBuildGitContextArgs(t *testing.T) {
	// With explicit json=true, min=true (the defaults)
	args := map[string]interface{}{
		"path":         "/repo",
		"include_diff": true,
		"max_commits":  float64(5),
		"json":         true,
		"min":          true,
	}

	got := buildGitContextArgs(args)
	want := []string{"git-context", "--path", "/repo", "--include-diff", "--max-commits", "5", "--json", "--min"}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("buildGitContextArgs() = %v, want %v", got, want)
	}

	// Verify flags can be disabled
	argsNoFlags := map[string]interface{}{
		"path": "/repo",
		"json": false,
		"min":  false,
	}
	gotNoFlags := buildGitContextArgs(argsNoFlags)
	wantNoFlags := []string{"git-context", "--path", "/repo"}
	if !reflect.DeepEqual(gotNoFlags, wantNoFlags) {
		t.Errorf("buildGitContextArgs(disabled) = %v, want %v", gotNoFlags, wantNoFlags)
	}
}

func TestGetBool(t *testing.T) {
	args := map[string]interface{}{
		"present_true":  true,
		"present_false": false,
		"string_val":    "true",
	}

	if !getBool(args, "present_true") {
		t.Error("getBool(present_true) should be true")
	}
	if getBool(args, "present_false") {
		t.Error("getBool(present_false) should be false")
	}
	if getBool(args, "missing") {
		t.Error("getBool(missing) should be false")
	}
	if getBool(args, "string_val") {
		t.Error("getBool(string_val) should be false (not a bool)")
	}
}

func TestGetInt(t *testing.T) {
	args := map[string]interface{}{
		"int_val":    42,
		"float_val":  float64(3.14),
		"int64_val":  int64(100),
		"string_val": "42",
	}

	if v, ok := getInt(args, "int_val"); !ok || v != 42 {
		t.Errorf("getInt(int_val) = %d, ok=%v, want 42", v, ok)
	}
	if v, ok := getInt(args, "float_val"); !ok || v != 3 {
		t.Errorf("getInt(float_val) = %d, ok=%v, want 3", v, ok)
	}
	if v, ok := getInt(args, "int64_val"); !ok || v != 100 {
		t.Errorf("getInt(int64_val) = %d, ok=%v, want 100", v, ok)
	}
	if _, ok := getInt(args, "string_val"); ok {
		t.Error("getInt(string_val) should return ok=false")
	}
	if _, ok := getInt(args, "missing"); ok {
		t.Error("getInt(missing) should return ok=false")
	}
}

func TestBuildTemplateArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic",
			args: map[string]interface{}{"file": "template.txt"},
			want: []string{"template", "--literal-vars", "--syntax", "brackets", "--json", "--min", "--", "template.txt"},
		},
		{
			name: "with syntax",
			args: map[string]interface{}{"file": "template.txt", "syntax": "braces"},
			want: []string{"template", "--literal-vars", "--syntax", "braces", "--json", "--min", "--", "template.txt"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildTemplateArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildTemplateArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildDiscoverTestsArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "empty (defaults to json only, --min intentionally omitted)",
			args: map[string]interface{}{},
			want: []string{"discover-tests", "--json"},
		},
		{
			name: "with path (defaults to json only)",
			args: map[string]interface{}{"path": "/project"},
			want: []string{"discover-tests", "--path", "/project", "--json"},
		},
		{
			name: "with json explicitly true",
			args: map[string]interface{}{"json": true},
			want: []string{"discover-tests", "--json"},
		},
		{
			name: "with json disabled",
			args: map[string]interface{}{"json": false},
			want: []string{"discover-tests"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildDiscoverTestsArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildDiscoverTestsArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildDetectArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "empty (defaults to json only, --min intentionally omitted)",
			args: map[string]interface{}{},
			want: []string{"detect", "--json"},
		},
		{
			name: "with path (defaults to json only)",
			args: map[string]interface{}{"path": "/project"},
			want: []string{"detect", "--path", "/project", "--json"},
		},
		{
			name: "with json disabled",
			args: map[string]interface{}{"json": false},
			want: []string{"detect"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildDetectArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildDetectArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildRepoRootArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "empty",
			args: map[string]interface{}{},
			want: []string{"repo-root"},
		},
		{
			name: "with path",
			args: map[string]interface{}{"path": "/subdir"},
			want: []string{"repo-root", "--path", "/subdir"},
		},
		{
			name: "with validate",
			args: map[string]interface{}{"validate": true},
			want: []string{"repo-root", "--validate"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildRepoRootArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildRepoRootArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildArgsDispatcher(t *testing.T) {
	// Note: Many commands now default to --json --min, so expected lengths are higher
	tests := []struct {
		command string
		args    map[string]interface{}
		wantLen int // Just verify length since we test individual functions above
	}{
		{"tree", map[string]interface{}{"path": "."}, 3},
		{"grep", map[string]interface{}{"pattern": "x", "paths": []interface{}{"f"}}, 3},
		{"multiexists", map[string]interface{}{"paths": []interface{}{"a"}}, 5}, // now includes --json --min
		{"template", map[string]interface{}{"file": "f"}, 2},
		{"discover_tests", map[string]interface{}{}, 2},                    // --json only, --min intentionally omitted
		{"multigrep", map[string]interface{}{"keywords": "a,b"}, 5},        // now includes --json --min
		{"detect", map[string]interface{}{}, 2},                            // --json only, --min intentionally omitted
		{"count", map[string]interface{}{"mode": "lines", "path": "f"}, 6}, // now includes --json --min
		{"git_context", map[string]interface{}{}, 3},                       // now includes --json --min
		{"repo_root", map[string]interface{}{}, 1},
		{"git_changes", map[string]interface{}{}, 3}, // now includes --json --min
	}

	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			got, err := buildArgs(tt.command, tt.args)
			if err != nil {
				t.Errorf("buildArgs(%s) error = %v", tt.command, err)
				return
			}
			if len(got) < tt.wantLen {
				t.Errorf("buildArgs(%s) returned %d args, want at least %d", tt.command, len(got), tt.wantLen)
			}
		})
	}
}

// Defends the one-registry rule both ways: a tool with no builder would be
// advertised and then fail on call, and a builder with no tool is unreachable
// dead wiring. With a switch neither could be caught for the second direction.
func TestToolListAndCommandRegistryMatchExactly(t *testing.T) {
	tools := map[string]bool{}
	for _, tool := range GetToolDefinitions() {
		cmdName := strings.TrimPrefix(tool.Name, ToolPrefix)
		tools[cmdName] = true
		if _, ok := commandRegistry[cmdName]; !ok {
			t.Errorf("tool %s has no entry in commandRegistry", tool.Name)
		}
		if _, err := buildArgs(cmdName, map[string]interface{}{}); err != nil {
			t.Errorf("buildArgs(%s) = %v; every registered tool must dispatch", cmdName, err)
		}
	}
	for cmdName, build := range commandRegistry {
		if build == nil {
			t.Errorf("commandRegistry[%s] has a nil builder", cmdName)
		}
		if !tools[cmdName] {
			t.Errorf("commandRegistry has %q but GetToolDefinitions has no tool for it", cmdName)
		}
	}
}

func TestBuildArgsUnknownCommand(t *testing.T) {
	_, err := buildArgs("unknown_command", map[string]interface{}{})
	if err == nil {
		t.Error("Expected error for unknown command")
	}
}

// extract_relevant and extract_links moved to llm-extract-axi. A call to either
// must be rejected as unknown, not silently run something.
func TestRemovedExtractToolsAreRejectedAsUnknown(t *testing.T) {
	for _, name := range []string{"extract_relevant", "extract_links"} {
		if _, err := buildArgs(name, map[string]interface{}{"context": "c", "url": "u"}); err == nil {
			t.Errorf("buildArgs(%s) succeeded, want unknown command", name)
		}
	}
}

// The four workflow tools moved to cadence (epic 11.2 T3). A call must fail
// with the same moved-command text the CLI prints — naming the cadence
// replacement — before any binary is exec'd: not "unknown command", which
// tells an agent nothing, and not silently run something. The messages are
// pinned in removed_commands_test.go on the CLI side; the two must match.
func TestMovedToolsReturnTheCadenceError(t *testing.T) {
	for _, c := range []struct{ tool, message string }{
		{"plan_type", `command "plan-type" has moved to cadence: run "cadence plan type" instead`},
		{"project_components", `command "project-components" has moved to cadence: run "cadence plan components" instead`},
		{"tier_classifier", `command "tier-classifier" has moved to cadence: run "cadence tier classify" instead`},
		{"diff_smell", `command "diff-smell" has moved to cadence: run "cadence diff smell" instead`},
	} {
		t.Run(c.tool, func(t *testing.T) {
			if _, err := buildArgs(c.tool, map[string]interface{}{}); err == nil || err.Error() != c.message {
				t.Errorf("buildArgs(%s) = %v, want %q", c.tool, err, c.message)
			}
			// ExecuteHandler is the MCP call path. The moved error must come
			// back as the call's error, with no output, without exec'ing anything.
			for _, args := range []map[string]interface{}{{}, {"format": "json"}} {
				out, err := ExecuteHandler(ToolPrefix+c.tool, args)
				if err == nil || err.Error() != c.message {
					t.Errorf("ExecuteHandler(%s, %v) = %v, want %q", c.tool, args, err, c.message)
				}
				if out != "" {
					t.Errorf("ExecuteHandler(%s) returned output with the error: %q", c.tool, out)
				}
			}
		})
	}
}

func TestNormalizeArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want map[string]interface{}
	}{
		{
			name: "nil args",
			args: nil,
			want: nil,
		},
		{
			name: "empty args",
			args: map[string]interface{}{},
			want: map[string]interface{}{},
		},
		{
			name: "no aliases needed",
			args: map[string]interface{}{"path": "/tmp", "recursive": true},
			want: map[string]interface{}{"path": "/tmp", "recursive": true},
		},
		{
			name: "target -> path alias",
			args: map[string]interface{}{"target": "/tmp", "mode": "files"},
			want: map[string]interface{}{"path": "/tmp", "mode": "files"},
		},
		{
			name: "dir -> path alias",
			args: map[string]interface{}{"dir": "/home", "depth": 3},
			want: map[string]interface{}{"path": "/home", "depth": 3},
		},
		{
			name: "template is not aliased to file",
			args: map[string]interface{}{"template": "my.tmpl", "vars": map[string]interface{}{"x": 1}},
			want: map[string]interface{}{"template": "my.tmpl", "vars": map[string]interface{}{"x": 1}},
		},
		{
			name: "canonical takes precedence over alias",
			args: map[string]interface{}{"path": "/correct", "target": "/ignored"},
			want: map[string]interface{}{"path": "/correct", "target": "/ignored"},
		},
		{
			name: "package -> manifest alias",
			args: map[string]interface{}{"package": "package.json"},
			want: map[string]interface{}{"manifest": "package.json"},
		},
		{
			name: "regex -> pattern alias",
			args: map[string]interface{}{"regex": "TODO.*"},
			want: map[string]interface{}{"pattern": "TODO.*"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("normalizeArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNormalizeArgsIntegration(t *testing.T) {
	// Test that aliases work end-to-end through buildArgs
	tests := []struct {
		name    string
		command string
		args    map[string]interface{}
		wantArg string // Check that this argument appears in output
	}{
		{
			name:    "count with target alias",
			command: "count",
			args:    map[string]interface{}{"mode": "checkboxes", "target": "/readme.md"},
			wantArg: "--path",
		},
		{
			name:    "tree with dir alias",
			command: "tree",
			args:    map[string]interface{}{"dir": "/src"},
			wantArg: "--path",
		},
		{
			name:    "template with template alias for file",
			command: "template",
			args:    map[string]interface{}{"template": "my.tmpl"},
			wantArg: "my.tmpl",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildArgs(tt.command, tt.args)
			if err != nil {
				t.Fatalf("buildArgs() error = %v", err)
			}
			found := false
			for _, arg := range got {
				if arg == tt.wantArg {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("buildArgs() = %v, expected to contain %q", got, tt.wantArg)
			}
		})
	}
}

func TestBuildGitChangesArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "empty (defaults to json+min)",
			args: map[string]interface{}{},
			want: []string{"git-changes", "--json", "--min"},
		},
		{
			name: "with path (defaults to json+min)",
			args: map[string]interface{}{"path": ".planning/"},
			want: []string{"git-changes", "--path", ".planning/", "--json", "--min"},
		},
		{
			name: "exclude untracked (defaults to json+min)",
			args: map[string]interface{}{"include_untracked": false},
			want: []string{"git-changes", "--include-untracked=false", "--json", "--min"},
		},
		{
			name: "staged only (defaults to json+min)",
			args: map[string]interface{}{"staged_only": true},
			want: []string{"git-changes", "--staged-only", "--json", "--min"},
		},
		{
			name: "all options",
			args: map[string]interface{}{"path": ".planning/", "include_untracked": false, "staged_only": true, "json": true, "min": true},
			want: []string{"git-changes", "--path", ".planning/", "--include-untracked=false", "--staged-only", "--json", "--min"},
		},
		{
			name: "with json+min disabled",
			args: map[string]interface{}{"json": false, "min": false},
			want: []string{"git-changes"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildGitChangesArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildGitChangesArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildYamlGetArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic get (defaults to json+min)",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "helper.llm"},
			want: []string{"yaml", "get", "--file", "/tmp/config.yaml", "--json", "--min", "--", "helper.llm"},
		},
		{
			name: "with default value",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "missing.key", "default": "fallback"},
			want: []string{"yaml", "get", "--file", "/tmp/config.yaml", "--default", "fallback", "--json", "--min", "--", "missing.key"},
		},
		{
			name: "with json+min disabled",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "helper.llm", "json": false, "min": false},
			want: []string{"yaml", "get", "--file", "/tmp/config.yaml", "--", "helper.llm"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildYamlGetArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildYamlGetArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildYamlSetArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic set (defaults to json+min)",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "helper.llm", "value": "claude"},
			want: []string{"yaml", "set", "--file", "/tmp/config.yaml", "--json", "--min", "--", "helper.llm", "claude"},
		},
		{
			name: "with create flag",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "new.key", "value": "newvalue", "create": true},
			want: []string{"yaml", "set", "--file", "/tmp/config.yaml", "--create", "--json", "--min", "--", "new.key", "newvalue"},
		},
		{
			name: "with json+min disabled",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "helper.llm", "value": "claude", "json": false, "min": false},
			want: []string{"yaml", "set", "--file", "/tmp/config.yaml", "--", "helper.llm", "claude"},
		},
		{
			name: "with dry_run flag",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "helper.llm", "value": "claude", "dry_run": true},
			want: []string{"yaml", "set", "--file", "/tmp/config.yaml", "--dry-run", "--json", "--min", "--", "helper.llm", "claude"},
		},
		{
			name: "with quiet flag",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "helper.llm", "value": "claude", "quiet": true},
			want: []string{"yaml", "set", "--file", "/tmp/config.yaml", "--quiet", "--json", "--min", "--", "helper.llm", "claude"},
		},
		{
			name: "with both dry_run and quiet",
			args: map[string]interface{}{"file": "/tmp/config.yaml", "key": "helper.llm", "value": "claude", "dry_run": true, "quiet": true},
			want: []string{"yaml", "set", "--file", "/tmp/config.yaml", "--dry-run", "--quiet", "--json", "--min", "--", "helper.llm", "claude"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildYamlSetArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildYamlSetArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildYamlMultigetArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic multiget (defaults to json+min)",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"keys": []interface{}{"helper.llm", "project.type"},
			},
			want: []string{"yaml", "multiget", "--file", "/tmp/config.yaml", "--json", "--min", "--", "helper.llm", "project.type"},
		},
		{
			name: "with json+min disabled",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"keys": []interface{}{"helper.llm"},
				"json": false,
				"min":  false,
			},
			want: []string{"yaml", "multiget", "--file", "/tmp/config.yaml", "--", "helper.llm"},
		},
		{
			name: "with defaults as JSON object",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"keys": []interface{}{"helper.llm", "missing.key"},
				"defaults": map[string]interface{}{
					"missing.key": "default_value",
				},
			},
			want: []string{"yaml", "multiget", "--file", "/tmp/config.yaml", "--defaults", `{"missing.key":"default_value"}`, "--json", "--min", "--", "helper.llm", "missing.key"},
		},
		{
			name: "with empty defaults (should not add flag)",
			args: map[string]interface{}{
				"file":     "/tmp/config.yaml",
				"keys":     []interface{}{"helper.llm"},
				"defaults": map[string]interface{}{},
			},
			want: []string{"yaml", "multiget", "--file", "/tmp/config.yaml", "--json", "--min", "--", "helper.llm"},
		},
		{
			name: "with required_file parameter",
			args: map[string]interface{}{
				"file":          "/tmp/config.yaml",
				"keys":          []interface{}{"helper.llm"},
				"required_file": "/tmp/required-keys.txt",
			},
			want: []string{"yaml", "multiget", "--file", "/tmp/config.yaml", "--required-file", "/tmp/required-keys.txt", "--json", "--min", "--", "helper.llm"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildYamlMultigetArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildYamlMultigetArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildYamlMultisetArgs(t *testing.T) {
	tests := []struct {
		name          string
		args          map[string]interface{}
		wantPrefix    []string
		wantContains  []string
		wantSuffix    []string
		skipDeepEqual bool
	}{
		{
			name: "basic multiset (defaults to json+min)",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"pairs": map[string]interface{}{
					"helper.llm": "claude",
				},
			},
			wantPrefix:    []string{"yaml", "multiset", "--file", "/tmp/config.yaml"},
			wantContains:  []string{"helper.llm", "claude"},
			wantSuffix:    []string{"--json", "--min"},
			skipDeepEqual: true,
		},
		{
			name: "with create flag",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"pairs": map[string]interface{}{
					"key": "value",
				},
				"create": true,
			},
			wantPrefix:    []string{"yaml", "multiset", "--file", "/tmp/config.yaml"},
			wantContains:  []string{"key", "value", "--create"},
			wantSuffix:    []string{"--json", "--min"},
			skipDeepEqual: true,
		},
		{
			name: "with dry_run flag",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"pairs": map[string]interface{}{
					"key": "value",
				},
				"dry_run": true,
			},
			wantPrefix:    []string{"yaml", "multiset", "--file", "/tmp/config.yaml"},
			wantContains:  []string{"key", "value", "--dry-run"},
			wantSuffix:    []string{"--json", "--min"},
			skipDeepEqual: true,
		},
		{
			name: "with quiet flag",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"pairs": map[string]interface{}{
					"key": "value",
				},
				"quiet": true,
			},
			wantPrefix:    []string{"yaml", "multiset", "--file", "/tmp/config.yaml"},
			wantContains:  []string{"key", "value", "--quiet"},
			wantSuffix:    []string{"--json", "--min"},
			skipDeepEqual: true,
		},
		{
			name: "with both dry_run and quiet",
			args: map[string]interface{}{
				"file": "/tmp/config.yaml",
				"pairs": map[string]interface{}{
					"key": "value",
				},
				"dry_run": true,
				"quiet":   true,
			},
			wantPrefix:    []string{"yaml", "multiset", "--file", "/tmp/config.yaml"},
			wantContains:  []string{"key", "value", "--dry-run", "--quiet"},
			wantSuffix:    []string{"--json", "--min"},
			skipDeepEqual: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildYamlMultisetArgs(tt.args)

			// Check prefix
			for i, want := range tt.wantPrefix {
				if i >= len(got) || got[i] != want {
					t.Errorf("buildYamlMultisetArgs() prefix mismatch at %d: got %v, want prefix %v", i, got, tt.wantPrefix)
					return
				}
			}

			// Check that expected elements are present
			for _, want := range tt.wantContains {
				found := false
				for _, g := range got {
					if g == want {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("buildYamlMultisetArgs() = %v, missing expected element %q", got, want)
				}
			}
		})
	}
}

func TestBuildRuntimeArgs(t *testing.T) {
	tests := []struct {
		name string
		args map[string]interface{}
		want []string
	}{
		{
			name: "basic with start only (defaults to json+min)",
			args: map[string]interface{}{
				"start": float64(1735800000),
			},
			want: []string{"runtime", "--start", "1735800000", "--json", "--min"},
		},
		{
			name: "with start and end",
			args: map[string]interface{}{
				"start": float64(1735800000),
				"end":   float64(1735800127),
			},
			want: []string{"runtime", "--start", "1735800000", "--end", "1735800127", "--json", "--min"},
		},
		{
			name: "with format",
			args: map[string]interface{}{
				"start":  float64(1735800000),
				"format": "secs",
			},
			want: []string{"runtime", "--start", "1735800000", "--format", "secs", "--json", "--min"},
		},
		{
			name: "with precision",
			args: map[string]interface{}{
				"start":     float64(1735800000),
				"precision": float64(2),
			},
			want: []string{"runtime", "--start", "1735800000", "--precision", "2", "--json", "--min"},
		},
		{
			name: "with label",
			args: map[string]interface{}{
				"start": float64(1735800000),
				"label": true,
			},
			want: []string{"runtime", "--start", "1735800000", "--label", "--json", "--min"},
		},
		{
			name: "with raw",
			args: map[string]interface{}{
				"start": float64(1735800000),
				"raw":   true,
			},
			want: []string{"runtime", "--start", "1735800000", "--raw", "--json", "--min"},
		},
		{
			name: "with all options",
			args: map[string]interface{}{
				"start":     float64(1735800000),
				"end":       float64(1735800127),
				"format":    "mins-secs",
				"precision": float64(0),
				"label":     true,
				"raw":       true,
			},
			want: []string{"runtime", "--start", "1735800000", "--end", "1735800127", "--format", "mins-secs", "--precision", "0", "--label", "--raw", "--json", "--min"},
		},
		{
			name: "with json+min disabled",
			args: map[string]interface{}{
				"start": float64(1735800000),
				"json":  false,
				"min":   false,
			},
			want: []string{"runtime", "--start", "1735800000"},
		},
		{
			name: "with int64 start",
			args: map[string]interface{}{
				"start": int64(1735800000),
			},
			want: []string{"runtime", "--start", "1735800000", "--json", "--min"},
		},
		{
			name: "with int start",
			args: map[string]interface{}{
				"start": int(1735800000),
			},
			want: []string{"runtime", "--start", "1735800000", "--json", "--min"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildRuntimeArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildRuntimeArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetInt64(t *testing.T) {
	tests := []struct {
		name   string
		args   map[string]interface{}
		key    string
		want   int64
		wantOK bool
	}{
		{
			name:   "float64 value",
			args:   map[string]interface{}{"val": float64(1735800000)},
			key:    "val",
			want:   1735800000,
			wantOK: true,
		},
		{
			name:   "int value",
			args:   map[string]interface{}{"val": int(1735800000)},
			key:    "val",
			want:   1735800000,
			wantOK: true,
		},
		{
			name:   "int64 value",
			args:   map[string]interface{}{"val": int64(1735800000)},
			key:    "val",
			want:   1735800000,
			wantOK: true,
		},
		{
			name:   "missing key",
			args:   map[string]interface{}{},
			key:    "val",
			want:   0,
			wantOK: false,
		},
		{
			name:   "string value",
			args:   map[string]interface{}{"val": "1735800000"},
			key:    "val",
			want:   0,
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := getInt64(tt.args, tt.key)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("getInt64() = (%v, %v), want (%v, %v)", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// Defends the five epic 20 builders: each file, title and dot path reaches
// the CLI as a positional after "--", so a markdown file or JSON path spelled
// like an option ("-x.md", "--json") is read as data, never as a flag; and no
// builder adds --json or --min itself, so the call's format alone decides the
// encoding.
func TestBuildMarkdownAndJSONQueryArgs(t *testing.T) {
	tests := []struct {
		name  string
		build func(map[string]interface{}) []string
		args  map[string]interface{}
		want  []string
	}{
		{"headers", buildMarkdownHeadersArgs,
			map[string]interface{}{"file": "PLAN.md"},
			[]string{"markdown", "headers", "--", "PLAN.md"}},
		{"headers with a string level", buildMarkdownHeadersArgs,
			map[string]interface{}{"file": "PLAN.md", "level": "1,2"},
			[]string{"markdown", "headers", "--level", "1,2", "--", "PLAN.md"}},
		{"headers with a number level", buildMarkdownHeadersArgs,
			map[string]interface{}{"file": "PLAN.md", "level": float64(2)},
			[]string{"markdown", "headers", "--level", "2", "--", "PLAN.md"}},
		{"headers with a dash file", buildMarkdownHeadersArgs,
			map[string]interface{}{"file": "--json"},
			[]string{"markdown", "headers", "--", "--json"}},
		{"section", buildMarkdownSectionArgs,
			map[string]interface{}{"file": "PLAN.md", "title": "Tasks"},
			[]string{"markdown", "section", "--", "PLAN.md", "Tasks"}},
		{"section with the header", buildMarkdownSectionArgs,
			map[string]interface{}{"file": "PLAN.md", "title": "-Tasks", "include_header": true},
			[]string{"markdown", "section", "--include-header", "--", "PLAN.md", "-Tasks"}},
		{"frontmatter", buildMarkdownFrontmatterArgs,
			map[string]interface{}{"file": "PLAN.md"},
			[]string{"markdown", "frontmatter", "--", "PLAN.md"}},
		{"tasks", buildMarkdownTasksArgs,
			map[string]interface{}{"file": "PLAN.md"},
			[]string{"markdown", "tasks", "--", "PLAN.md"}},
		{"tasks summary", buildMarkdownTasksArgs,
			map[string]interface{}{"file": "PLAN.md", "summary": true},
			[]string{"markdown", "tasks", "--summary", "--", "PLAN.md"}},
		{"codeblocks", buildMarkdownCodeblocksArgs,
			map[string]interface{}{"file": "PLAN.md"},
			[]string{"markdown", "codeblocks", "--", "PLAN.md"}},
		{"codeblocks with a language", buildMarkdownCodeblocksArgs,
			map[string]interface{}{"file": "PLAN.md", "language": "go"},
			[]string{"markdown", "codeblocks", "--language", "go", "--", "PLAN.md"}},
		{"codeblocks list-only", buildMarkdownCodeblocksArgs,
			map[string]interface{}{"file": "PLAN.md", "list": true},
			[]string{"markdown", "codeblocks", "--list", "--", "PLAN.md"}},
		{"json query", buildJSONQueryArgs,
			map[string]interface{}{"file": "a.json", "path": "users[0].name"},
			[]string{"json", "query", "--", "a.json", "users[0].name"}},
		{"json query with a dash path", buildJSONQueryArgs,
			map[string]interface{}{"file": "a.json", "path": "-1"},
			[]string{"json", "query", "--", "a.json", "-1"}},
		{"no arguments", buildJSONQueryArgs,
			map[string]interface{}{},
			[]string{"json", "query"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.build(tt.args); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Defends the alias table against the json_query schema: "file" and "path"
// are both canonical names there, so normalizeArgs must leave a call that
// sends both as it is. Were "path" (the dot path) remapped to "file", the
// query would read the dot path as a file name.
func TestJSONQueryFileAndPathSurviveNormalization(t *testing.T) {
	got, err := buildArgs("json_query", map[string]interface{}{"file": "a.json", "path": "x.y"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"json", "query", "--", "a.json", "x.y"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buildArgs(json_query) = %q, want %q", got, want)
	}
}

// Defends epic 38 T3 for MCP clients: highest now applies the .gitignore
// rule, so a client ranking an ignored directory (a .planning/ listed in
// .gitignore) got next "1" with no way to restore the real answer. The tool
// must advertise no_gitignore and pass it through as --no-gitignore.
func TestBuildHighestArgsPassesNoGitignore(t *testing.T) {
	for _, tc := range []struct {
		args map[string]interface{}
		want []string
	}{
		{map[string]interface{}{"path": "p"}, []string{"highest", "--path", "p", "--json", "--min"}},
		{map[string]interface{}{"path": "p", "no_gitignore": true}, []string{"highest", "--path", "p", "--no-gitignore", "--json", "--min"}},
		{map[string]interface{}{"path": "p", "no_gitignore": false}, []string{"highest", "--path", "p", "--json", "--min"}},
	} {
		if got := buildHighestArgs(tc.args); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("buildHighestArgs(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}

	for _, tool := range GetToolDefinitions() {
		if tool.Name != ToolPrefix+"highest" {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Properties["no_gitignore"].Type != "boolean" {
			t.Errorf("highest schema must advertise no_gitignore as a boolean: %s", tool.InputSchema)
		}
		return
	}
	t.Fatal("no highest tool registered")
}

// Defends the three remaining search/count MCP tools against accepting
// no_gitignore and silently dropping it: each schema advertises the boolean and
// each builder passes the CLI's actual --no-gitignore flag, with false omitted.
func TestSearchAndCountToolsPassNoGitignore(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func(map[string]interface{}) []string
		args  map[string]interface{}
		want  []string
	}{
		{"grep", buildGrepArgs, map[string]interface{}{"pattern": "x", "paths": []interface{}{"p"}, "no_gitignore": true}, []string{"grep", "--no-gitignore", "--", "x", "p"}},
		{"multigrep", buildMultigrepArgs, map[string]interface{}{"keywords": "x", "path": "p", "no_gitignore": true}, []string{"multigrep", "--keywords", "x", "--path", "p", "--no-gitignore", "--json", "--min"}},
		{"count", buildCountArgs, map[string]interface{}{"mode": "files", "path": "p", "no_gitignore": true}, []string{"count", "--mode", "files", "--path", "p", "--no-gitignore", "--json", "--min"}},
		{"grep false", buildGrepArgs, map[string]interface{}{"pattern": "x", "paths": []interface{}{"p"}, "no_gitignore": false}, []string{"grep", "--", "x", "p"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.build(tc.args); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("build(%v) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}

	found := map[string]bool{}
	for _, tool := range GetToolDefinitions() {
		name := strings.TrimPrefix(tool.Name, ToolPrefix)
		if name != "grep" && name != "multigrep" && name != "count" {
			continue
		}
		found[name] = true
		var schema struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Properties["no_gitignore"].Type != "boolean" {
			t.Errorf("%s schema must advertise no_gitignore as a boolean: %s", tool.Name, tool.InputSchema)
		}
	}
	if len(found) != 3 {
		t.Fatalf("want grep, multigrep and count tools registered, found %v", found)
	}
}

// Defends epic 38 fix F1: discover-tests and detect apply the .gitignore rule
// and honour --no-gitignore on the CLI, but their MCP tools neither advertised
// no_gitignore nor forwarded it, so a client sending no_gitignore: true was
// silently ignored and could not see an ignored test directory or marker.
func TestBuildDiscoverTestsAndDetectArgsPassNoGitignore(t *testing.T) {
	for _, tc := range []struct {
		build func(map[string]interface{}) []string
		args  map[string]interface{}
		want  []string
	}{
		{buildDiscoverTestsArgs, map[string]interface{}{"path": "p"}, []string{"discover-tests", "--path", "p", "--json"}},
		{buildDiscoverTestsArgs, map[string]interface{}{"path": "p", "no_gitignore": true}, []string{"discover-tests", "--path", "p", "--no-gitignore", "--json"}},
		{buildDiscoverTestsArgs, map[string]interface{}{"path": "p", "no_gitignore": false}, []string{"discover-tests", "--path", "p", "--json"}},
		{buildDetectArgs, map[string]interface{}{"path": "p"}, []string{"detect", "--path", "p", "--json"}},
		{buildDetectArgs, map[string]interface{}{"path": "p", "no_gitignore": true}, []string{"detect", "--path", "p", "--no-gitignore", "--json"}},
		{buildDetectArgs, map[string]interface{}{"path": "p", "no_gitignore": false}, []string{"detect", "--path", "p", "--json"}},
	} {
		if got := tc.build(tc.args); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("build(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}

	found := map[string]bool{}
	for _, tool := range GetToolDefinitions() {
		if tool.Name != ToolPrefix+"discover_tests" && tool.Name != ToolPrefix+"detect" {
			continue
		}
		found[tool.Name] = true
		var schema struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Properties["no_gitignore"].Type != "boolean" {
			t.Errorf("%s schema must advertise no_gitignore as a boolean: %s", tool.Name, tool.InputSchema)
		}
	}
	if len(found) != 2 {
		t.Fatalf("want discover_tests and detect tools registered, found %v", found)
	}
}
