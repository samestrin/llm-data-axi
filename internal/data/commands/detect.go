package commands

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

var (
	detectJSON    bool
	detectPath    string
	detectMinimal bool
	detectDirs    string
)

// MultiDetectResult holds per-directory detection results. Help carries the
// next steps when no component directory exists, so an empty components map
// is not a dead end (epic 22).
type MultiDetectResult struct {
	Components map[string]DetectResult `json:"components"`
	Help       []string                `json:"help,omitempty"`
}

// DetectResult represents the project detection result
type DetectResult struct {
	Stack          string `json:"stack"`
	Language       string `json:"language"`
	PackageManager string `json:"package_manager"`
	Framework      string `json:"framework"`
	HasTests       bool   `json:"has_tests"`
	PytestAvail    bool   `json:"pytest_available"`
	// Help carries the next steps when no stack was detected, so an unknown
	// stack is not a dead end (epic 22). Absent on a detected stack.
	Help []string `json:"help,omitempty"`
}

// newDetectCmd creates the detect command
func newDetectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "detect",
		Short: "Detect project type and technology stack",
		Long: `Detect project type, language, package manager, and framework.

Output fields (TOON and --json):
  stack: node | python | go | rust | java | ruby | php | dotnet | unknown
  language: typescript | javascript | python | go | rust | java | ruby | php | csharp | unknown
  package_manager: npm | yarn | pnpm | pip | poetry | go | cargo | maven | bundler | composer
  framework: nextjs | remix | express | fastapi | django | flask | gin | actix | spring | rails
  has_tests: true | false
  pytest_available: true | false

Follows the repository's .gitignore files, as grep does: a marker file or
test directory a .gitignore ignores is not detected, in --path and in each
--dirs entry. A dotfile marker is still detected. A .gitignore that cannot be
read is exit 1 naming it. --no-gitignore turns the rule off.

Examples:
  llm-data detect
  llm-data detect --path ../service
  llm-data detect --dirs backend,frontend
  llm-data detect --no-gitignore`,
		Args: cobra.NoArgs,
		RunE: runDetect,
	}

	cmd.Flags().StringVar(&detectPath, "path", ".", "Project path to analyze")
	cmd.Flags().StringVar(&detectDirs, "dirs", "", "Comma-separated subdirectories to detect per-component (e.g., backend,frontend)")
	cmd.Flags().BoolVar(&detectJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&detectMinimal, "min", false, "Minimal --json or --plain output (no effect on TOON)")

	return cmd
}

func runDetect(cmd *cobra.Command, args []string) error {
	path, err := filepath.Abs(detectPath)
	if err != nil {
		return fmt.Errorf("invalid path: %w", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("path does not exist: %s", path)
	}
	if !info.IsDir() {
		return fmt.Errorf("path is not a directory: %s", path)
	}

	// detect walks nothing, but a marker or test directory the repository's
	// .gitignore ignores is not detected, as a walk would not reach it.
	noGitignore, _ := cmd.Flags().GetBool("no-gitignore")
	rule, err := newWalkRule(path, true, noGitignore)
	if err != nil {
		return err
	}
	warnIgnoredRoot(cmd, rule.ignorer, path)

	formatter := output.New(detectJSON, detectMinimal, cmd.OutOrStdout())

	// Multi-directory mode
	if detectDirs != "" {
		dirs := splitDirs(detectDirs)
		result := MultiDetectResult{
			Components: make(map[string]DetectResult),
		}
		for _, dir := range dirs {
			dirPath := filepath.Join(path, dir)
			if _, err := os.Stat(dirPath); os.IsNotExist(err) {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: directory %q does not exist, skipping\n", dir)
				continue
			}
			component, err := detectInDirWith(rule, dirPath)
			if err != nil {
				return err
			}
			result.Components[dir] = component
		}
		result.Help = emptyHelp(len(result.Components) == 0,
			"Check the --dirs names exist under --path",
			"Run `llm-data tree --path <dir>` to list subdirectories",
		)
		return formatter.Print(result, printMultiDetectText)
	}

	// Single directory mode (original behavior)
	detectResult, err := detectInDirWith(rule, path)
	if err != nil {
		return err
	}
	return formatter.Print(detectResult, printDetectText)
}

// splitDirs splits a comma-separated string into trimmed directory names.
func splitDirs(s string) []string {
	var dirs []string
	for _, d := range strings.Split(s, ",") {
		d = strings.TrimSpace(d)
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// detectInDir runs project detection on a single directory, reading no
// .gitignore.
func detectInDir(path string) DetectResult {
	result, _ := detectInDirWith(&walkRule{root: path}, path)
	return result
}

// detectInDirWith runs project detection on a single directory under rule,
// first reading the .gitignore of each directory from the rule's root down to
// path. One that cannot be read is an error.
func detectInDirWith(rule *walkRule, path string) (DetectResult, error) {
	if err := rule.enterDirsTo(filepath.Join(path, ".gitignore")); err != nil {
		return DetectResult{}, err
	}

	result := map[string]interface{}{
		"stack":            "unknown",
		"language":         "unknown",
		"package_manager":  "",
		"framework":        "",
		"has_tests":        false,
		"pytest_available": false,
	}

	// Detect by marker files. Each table is a slice, not a map, so the first
	// listed marker wins when a directory has several: ranging a map would let
	// the answer change from one run to the next.
	markers := []struct{ marker, stack, lang string }{
		{"package.json", "node", "javascript"},
		{"tsconfig.json", "node", "typescript"},
		{"pyproject.toml", "python", "python"},
		{"setup.py", "python", "python"},
		{"requirements.txt", "python", "python"},
		{"Pipfile", "python", "python"},
		{"go.mod", "go", "go"},
		{"go.sum", "go", "go"},
		{"Cargo.toml", "rust", "rust"},
		{"pom.xml", "java", "java"},
		{"build.gradle", "java", "java"},
		{"Gemfile", "ruby", "ruby"},
		{"composer.json", "php", "php"},
	}

	for _, m := range markers {
		if markerExists(rule, filepath.Join(path, m.marker)) {
			result["stack"] = m.stack
			result["language"] = m.lang
			break
		}
	}

	// Refine TypeScript detection
	if result["stack"] == "node" && markerExists(rule, filepath.Join(path, "tsconfig.json")) {
		result["language"] = "typescript"
	}

	// Detect package manager
	pmMarkers := []struct{ marker, pm string }{
		{"yarn.lock", "yarn"},
		{"pnpm-lock.yaml", "pnpm"},
		{"package-lock.json", "npm"},
		{"poetry.lock", "poetry"},
		{"Pipfile.lock", "pipenv"},
		{"requirements.txt", "pip"},
		{"go.sum", "go"},
		{"Cargo.lock", "cargo"},
		{"Gemfile.lock", "bundler"},
		{"composer.lock", "composer"},
	}

	for _, m := range pmMarkers {
		if markerExists(rule, filepath.Join(path, m.marker)) {
			result["package_manager"] = m.pm
			break
		}
	}

	// Detect framework
	frameworkMarkers := []struct{ marker, framework string }{
		{"next.config.js", "nextjs"},
		{"next.config.mjs", "nextjs"},
		{"next.config.ts", "nextjs"},
		{"remix.config.js", "remix"},
		{"nuxt.config.js", "nuxt"},
		{"nuxt.config.ts", "nuxt"},
		{"angular.json", "angular"},
		{"svelte.config.js", "sveltekit"},
	}

	for _, m := range frameworkMarkers {
		if markerExists(rule, filepath.Join(path, m.marker)) {
			result["framework"] = m.framework
			break
		}
	}

	// Detect tests
	testDirs := []string{"tests", "test", "__tests__", "spec", "e2e"}
	for _, testDir := range testDirs {
		if dirExists(filepath.Join(path, testDir)) && !detectIgnores(rule, filepath.Join(path, testDir)) {
			result["has_tests"] = true
			break
		}
	}

	// Check for pytest
	if result["stack"] == "python" {
		pyproject := filepath.Join(path, "pyproject.toml")
		if markerExists(rule, pyproject) {
			content, _ := os.ReadFile(pyproject)
			if containsString(string(content), "pytest") {
				result["pytest_available"] = true
			}
		}
		requirements := filepath.Join(path, "requirements.txt")
		if markerExists(rule, requirements) {
			content, _ := os.ReadFile(requirements)
			if containsString(string(content), "pytest") {
				result["pytest_available"] = true
			}
		}
	}

	return DetectResult{
		Stack:          result["stack"].(string),
		Language:       result["language"].(string),
		PackageManager: result["package_manager"].(string),
		Framework:      result["framework"].(string),
		HasTests:       result["has_tests"].(bool),
		PytestAvail:    result["pytest_available"].(bool),
		Help: emptyHelp(result["stack"] == "unknown",
			"Check the directory holds a project marker such as package.json, go.mod or pyproject.toml",
			"Run `llm-data tree --path <dir>` to see the directory layout",
		),
	}, nil
}

func printDetectText(w io.Writer, data interface{}) {
	r := data.(DetectResult)
	fmt.Fprintf(w, "STACK: %s\n", r.Stack)
	fmt.Fprintf(w, "LANGUAGE: %s\n", r.Language)
	fmt.Fprintf(w, "PACKAGE_MANAGER: %s\n", r.PackageManager)
	fmt.Fprintf(w, "FRAMEWORK: %s\n", r.Framework)
	fmt.Fprintf(w, "HAS_TESTS: %v\n", r.HasTests)
	fmt.Fprintf(w, "PYTEST_AVAILABLE: %v\n", r.PytestAvail)
}

func printMultiDetectText(w io.Writer, data interface{}) {
	r := data.(MultiDetectResult)

	// Sort component names for deterministic output
	names := make([]string, 0, len(r.Components))
	for name := range r.Components {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		c := r.Components[name]
		fmt.Fprintf(w, "--- %s ---\n", name)
		fmt.Fprintf(w, "STACK: %s\n", c.Stack)
		fmt.Fprintf(w, "LANGUAGE: %s\n", c.Language)
		fmt.Fprintf(w, "PACKAGE_MANAGER: %s\n", c.PackageManager)
		fmt.Fprintf(w, "FRAMEWORK: %s\n", c.Framework)
		fmt.Fprintf(w, "HAS_TESTS: %v\n", c.HasTests)
		fmt.Fprintf(w, "PYTEST_AVAILABLE: %v\n", c.PytestAvail)
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsSubstring(s, substr))
}

func containsSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// markerExists reports whether file path is there and rule keeps it. A marker
// is looked up by name, not walked to, so unlike skipFile a dotfile is kept
// unless a .gitignore ignores it.
func markerExists(rule *walkRule, path string) bool {
	return fileExists(path) && !detectIgnores(rule, path)
}

// detectIgnores reports whether a .gitignore rule reads ignores path. It is
// false under --no-gitignore, where rule has no ignorer.
func detectIgnores(rule *walkRule, path string) bool {
	return rule.ignorer != nil && rule.ignorer.IsIgnored(path)
}
