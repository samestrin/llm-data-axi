package commands

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

var (
	discoverTestsJSON    bool
	discoverTestsPath    string
	discoverTestsMinimal bool
)

// DiscoverTestsResult represents the test discovery result
type DiscoverTestsResult struct {
	Pattern        string `json:"pattern"`
	Framework      string `json:"framework"`
	TestRunner     string `json:"test_runner"`
	ConfigFile     string `json:"config_file"`
	SourceDir      string `json:"source_dir"`
	TestDir        string `json:"test_dir"`
	E2eDir         string `json:"e2e_dir"`
	UnitTestCount  int    `json:"unit_test_count"`
	E2eTestCount   int    `json:"e2e_test_count"`
	TotalTestCount int    `json:"total_test_count"`
	// Help carries the next steps when no tests were found, so a zero result
	// is not a dead end (epic 22). Absent when tests were found.
	Help []string `json:"help,omitempty"`
}

// newDiscoverTestsCmd creates the discover-tests command
func newDiscoverTestsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "discover-tests",
		Short: "Discover test patterns and infrastructure",
		Long: `Discover test patterns, runners, and infrastructure in a project.

Output fields (TOON and --json):
  pattern: SEPARATED | COLOCATED | UNKNOWN
  framework: wasp | nextjs | nuxt | angular | vue | remix
  test_runner: vitest | jest | mocha | pytest
  config_file: path to test config file
  source_dir: source directory
  test_dir: test directory
  e2e_dir: e2e test directory
  unit_test_count: number of unit test files
  e2e_test_count: number of e2e test files
  total_test_count: unit and e2e together

Follows the repository's .gitignore files, as grep does: a marker, config
file or test directory a .gitignore ignores is not reported, and test files
are counted without ignored files or dotfiles. A dotfile marker such as
.mocharc.js is still detected. A .gitignore that cannot be read is exit 1
naming it. --no-gitignore turns the rule off.

Examples:
  llm-data discover-tests
  llm-data discover-tests --path ../web --json
  llm-data discover-tests --no-gitignore`,
		Args: cobra.NoArgs,
		RunE: runDiscoverTests,
	}

	cmd.Flags().StringVar(&discoverTestsPath, "path", ".", "Project path to analyze")
	cmd.Flags().BoolVar(&discoverTestsJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&discoverTestsMinimal, "min", false, "Minimal --json or --plain output (no effect on TOON)")

	return cmd
}

func runDiscoverTests(cmd *cobra.Command, args []string) error {
	path, err := filepath.Abs(discoverTestsPath)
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

	noGitignore, _ := cmd.Flags().GetBool("no-gitignore")
	rule, err := newWalkRule(path, true, noGitignore)
	if err != nil {
		return err
	}
	warnIgnoredRoot(cmd, rule.ignorer, path)
	// The lookups by name pass over an entry the .gitignore files ignore,
	// but not a dotfile: .mocharc.js is a marker, not a hidden file.
	ignored := func(p string) bool { return rule.ignorer != nil && rule.ignorer.IsIgnored(p) }
	fileFound := func(p string) bool { return fileExists(p) && !ignored(p) }
	dirFound := func(p string) bool { return dirExists(p) && !ignored(p) }

	result := map[string]interface{}{
		"pattern":          "UNKNOWN",
		"framework":        "",
		"test_runner":      "",
		"config_file":      "",
		"source_dir":       "",
		"test_dir":         "",
		"e2e_dir":          "",
		"unit_test_count":  0,
		"e2e_test_count":   0,
		"total_test_count": 0,
	}

	// Detect framework
	frameworkMarkers := map[string]string{
		"main.wasp":       "wasp",
		"next.config.js":  "nextjs",
		"next.config.mjs": "nextjs",
		"next.config.ts":  "nextjs",
		"nuxt.config.js":  "nuxt",
		"nuxt.config.ts":  "nuxt",
		"angular.json":    "angular",
		"vue.config.js":   "vue",
		"remix.config.js": "remix",
	}

	for marker, framework := range frameworkMarkers {
		if fileFound(filepath.Join(path, marker)) {
			result["framework"] = framework
			break
		}
	}

	// Detect test runner and config
	testConfigs := []struct {
		file   string
		runner string
	}{
		{"vitest.config.ts", "vitest"},
		{"vitest.config.js", "vitest"},
		{"vitest.config.mts", "vitest"},
		{"jest.config.js", "jest"},
		{"jest.config.ts", "jest"},
		{"jest.config.json", "jest"},
		{".mocharc.js", "mocha"},
		{".mocharc.json", "mocha"},
		{"pytest.ini", "pytest"},
	}

	for _, cfg := range testConfigs {
		if fileFound(filepath.Join(path, cfg.file)) {
			result["test_runner"] = cfg.runner
			result["config_file"] = cfg.file
			break
		}
	}

	// Check package.json for test runner hints
	if result["test_runner"] == "" {
		packageJSON := filepath.Join(path, "package.json")
		if fileFound(packageJSON) {
			content, _ := os.ReadFile(packageJSON)
			contentStr := string(content)
			if strings.Contains(contentStr, "vitest") {
				result["test_runner"] = "vitest"
			} else if strings.Contains(contentStr, "jest") {
				result["test_runner"] = "jest"
			} else if strings.Contains(contentStr, "mocha") {
				result["test_runner"] = "mocha"
			}
		}
	}

	// Detect source directory
	sourceDirs := []string{"src", "lib", "app", "source", "packages"}
	for _, srcDir := range sourceDirs {
		if dirFound(filepath.Join(path, srcDir)) {
			result["source_dir"] = srcDir + "/"
			break
		}
	}

	// Detect test directories
	testDirs := []string{"tests", "test", "__tests__", "spec", "specs"}
	for _, testDir := range testDirs {
		testPath := filepath.Join(path, testDir)
		if dirFound(testPath) {
			result["test_dir"] = testDir + "/"
			count, err := countTestFiles(rule, testPath)
			if err != nil {
				return err
			}
			result["unit_test_count"] = count
			break
		}
	}

	// Detect e2e directory
	e2eDirs := []string{"e2e", "e2e-tests", "cypress", "playwright"}
	for _, e2eDir := range e2eDirs {
		e2ePath := filepath.Join(path, e2eDir)
		if dirFound(e2ePath) {
			result["e2e_dir"] = e2eDir + "/"
			count, err := countTestFiles(rule, e2ePath)
			if err != nil {
				return err
			}
			result["e2e_test_count"] = count
			break
		}
	}

	// Count colocated tests
	colocatedCount := 0
	if srcDir, ok := result["source_dir"].(string); ok && srcDir != "" {
		srcPath := filepath.Join(path, strings.TrimSuffix(srcDir, "/"))
		colocatedCount, err = countColocatedTests(rule, srcPath)
		if err != nil {
			return err
		}
	}

	// Determine pattern
	hasSeparateTests := result["test_dir"] != "" && result["unit_test_count"].(int) > 0
	hasColocatedTests := colocatedCount > 0

	if hasSeparateTests && !hasColocatedTests {
		result["pattern"] = "SEPARATED"
	} else if hasColocatedTests && !hasSeparateTests {
		result["pattern"] = "COLOCATED"
		result["unit_test_count"] = colocatedCount
	} else if hasSeparateTests && hasColocatedTests {
		result["pattern"] = "SEPARATED" // Prefer separated
	}

	// Calculate total
	result["total_test_count"] = result["unit_test_count"].(int) + result["e2e_test_count"].(int)

	// Build structured result
	discoverResult := DiscoverTestsResult{
		Pattern:        result["pattern"].(string),
		Framework:      result["framework"].(string),
		TestRunner:     result["test_runner"].(string),
		ConfigFile:     result["config_file"].(string),
		SourceDir:      result["source_dir"].(string),
		TestDir:        result["test_dir"].(string),
		E2eDir:         result["e2e_dir"].(string),
		UnitTestCount:  result["unit_test_count"].(int),
		E2eTestCount:   result["e2e_test_count"].(int),
		TotalTestCount: result["total_test_count"].(int),
	}
	discoverResult.Help = emptyHelp(discoverResult.TotalTestCount == 0,
		"Check --path points at the project root",
		"Test files are counted when their names contain .test., .spec., _test. or _spec.",
		"Run `llm-data tree --path <dir>` to see the project layout",
	)

	formatter := output.New(discoverTestsJSON, discoverTestsMinimal, cmd.OutOrStdout())
	return formatter.Print(discoverResult, printDiscoverTestsText)
}

func printDiscoverTestsText(w io.Writer, data interface{}) {
	r := data.(DiscoverTestsResult)
	fmt.Fprintf(w, "PATTERN: %s\n", r.Pattern)
	fmt.Fprintf(w, "FRAMEWORK: %s\n", r.Framework)
	fmt.Fprintf(w, "TEST_RUNNER: %s\n", r.TestRunner)
	fmt.Fprintf(w, "CONFIG_FILE: %s\n", r.ConfigFile)
	fmt.Fprintf(w, "SOURCE_DIR: %s\n", r.SourceDir)
	fmt.Fprintf(w, "TEST_DIR: %s\n", r.TestDir)
	fmt.Fprintf(w, "E2E_DIR: %s\n", r.E2eDir)
	fmt.Fprintf(w, "UNIT_TEST_COUNT: %d\n", r.UnitTestCount)
	fmt.Fprintf(w, "E2E_TEST_COUNT: %d\n", r.E2eTestCount)
	fmt.Fprintf(w, "TOTAL_TEST_COUNT: %d\n", r.TotalTestCount)
}

// countTestFiles counts the test files under dir, walked as grep walks: a
// .gitignore that cannot be read is an error, not a count.
func countTestFiles(rule *walkRule, dir string) (int, error) {
	count := 0
	testPatterns := []string{".test.", ".spec.", "_test.", "_spec."}

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			if info != nil && info.IsDir() {
				if rule.skipDir(path, info) {
					return filepath.SkipDir
				}
				if err == nil {
					return rule.enterDir(path)
				}
			}
			return nil
		}
		if rule.skipFile(path, info) {
			return nil
		}
		name := info.Name()
		for _, pattern := range testPatterns {
			if strings.Contains(name, pattern) {
				count++
				break
			}
		}
		return nil
	})

	return count, err
}

// countColocatedTests counts the test files beside the sources under dir.
func countColocatedTests(rule *walkRule, dir string) (int, error) {
	return countTestFiles(rule, dir)
}
