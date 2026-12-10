package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gitignoreProject builds a repository at a fresh temp dir with the .gitignore
// given and each file of files, and returns its path. The .git directory
// anchors the rule there, whatever repository the temp dir sits in.
func gitignoreProject(t *testing.T, gitignore string, files ...string) string {
	t.Helper()
	dir := realTempDir(t)
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if gitignore != "" {
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(gitignore), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("test()\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func discoverTestsJSONAt(t *testing.T, dir string, extra ...string) DiscoverTestsResult {
	t.Helper()
	var got DiscoverTestsResult
	runJSON(t, &got, append([]string{"discover-tests", "--path", dir}, extra...)...)
	return got
}

// Defends epic 38: discover-tests read no .gitignore, so a tests/ directory
// holding node_modules counted every vendored test file as the project's own.
func TestDiscoverTestsSkipsIgnoredTestFiles(t *testing.T) {
	dir := gitignoreProject(t, "node_modules\n",
		"tests/app.test.js",
		"tests/node_modules/dep/a.test.js",
		"tests/node_modules/dep/b.spec.js",
	)

	got := discoverTestsJSONAt(t, dir)
	if got.TestDir != "tests/" || got.UnitTestCount != 1 || got.TotalTestCount != 1 {
		t.Errorf("want tests/ with 1 test file, the ignored node_modules left out; got %+v", got)
	}

	all := discoverTestsJSONAt(t, dir, "--no-gitignore")
	if all.UnitTestCount != 3 || all.TotalTestCount != 3 {
		t.Errorf("--no-gitignore must count all 3 test files; got %+v", all)
	}
}

// Defends epic 38 for colocated tests: src/node_modules was walked and its
// test files counted as colocated ones.
func TestDiscoverTestsSkipsIgnoredColocatedTests(t *testing.T) {
	dir := gitignoreProject(t, "node_modules\n",
		"src/app.test.ts",
		"src/node_modules/dep/a.test.js",
	)

	got := discoverTestsJSONAt(t, dir)
	if got.Pattern != "COLOCATED" || got.UnitTestCount != 1 {
		t.Errorf("want COLOCATED with 1 test file; got %+v", got)
	}

	all := discoverTestsJSONAt(t, dir, "--no-gitignore")
	if all.UnitTestCount != 2 {
		t.Errorf("--no-gitignore must count both colocated test files; got %+v", all)
	}
}

// Defends epic 38 for the e2e count, which walks the same way.
func TestDiscoverTestsSkipsIgnoredE2ETests(t *testing.T) {
	dir := gitignoreProject(t, "node_modules\n",
		"e2e/login.spec.ts",
		"e2e/node_modules/dep/a.spec.ts",
	)

	got := discoverTestsJSONAt(t, dir)
	if got.E2eDir != "e2e/" || got.E2eTestCount != 1 {
		t.Errorf("want e2e/ with 1 test file; got %+v", got)
	}
}

// Defends the .gitignore files below the root: one inside tests/ is read as
// the walk enters it, as grep and count read it.
func TestDiscoverTestsReadsNestedGitignore(t *testing.T) {
	dir := gitignoreProject(t, "",
		"tests/app.test.js",
		"tests/fixtures/sample.test.js",
	)
	if err := os.WriteFile(filepath.Join(dir, "tests", ".gitignore"), []byte("fixtures/\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := discoverTestsJSONAt(t, dir)
	if got.UnitTestCount != 1 {
		t.Errorf("tests/.gitignore ignores fixtures/: want 1 test file; got %+v", got)
	}
}

// Defends skipDir in the count: a .git below the counted directory is
// another repository's internals, not the project's tests. --no-gitignore
// counts it, as grep then searches it.
func TestDiscoverTestsSkipsNestedGitDir(t *testing.T) {
	dir := gitignoreProject(t, "",
		"tests/app.test.js",
		"tests/.git/x.test.js",
	)

	got := discoverTestsJSONAt(t, dir)
	if got.UnitTestCount != 1 {
		t.Errorf("tests/.git must not be counted: want 1 test file; got %+v", got)
	}

	all := discoverTestsJSONAt(t, dir, "--no-gitignore")
	if all.UnitTestCount != 2 {
		t.Errorf("--no-gitignore must count tests/.git too; got %+v", all)
	}
}

// Defends the lookups by name: an ignored tests/ directory was reported as
// the project's test directory.
func TestDiscoverTestsIgnoredTestDirNotReported(t *testing.T) {
	dir := gitignoreProject(t, "tests/\n", "tests/app.test.js")

	got := discoverTestsJSONAt(t, dir)
	if got.TestDir != "" || got.UnitTestCount != 0 || got.Pattern != "UNKNOWN" {
		t.Errorf("an ignored tests/ must not be reported; got %+v", got)
	}

	all := discoverTestsJSONAt(t, dir, "--no-gitignore")
	if all.TestDir != "tests/" || all.UnitTestCount != 1 {
		t.Errorf("--no-gitignore must report tests/; got %+v", all)
	}
}

// Defends the marker files: the rule hides a marker the .gitignore ignores,
// but a dotfile marker is a marker, not a hidden file to leave out.
func TestDiscoverTestsMarkerFilesFollowGitignore(t *testing.T) {
	dir := gitignoreProject(t, "jest.config.js\n", "jest.config.js", ".mocharc.js")

	got := discoverTestsJSONAt(t, dir)
	if got.TestRunner != "mocha" || got.ConfigFile != ".mocharc.js" {
		t.Errorf("want the ignored jest.config.js passed over and .mocharc.js detected; got %+v", got)
	}

	all := discoverTestsJSONAt(t, dir, "--no-gitignore")
	if all.TestRunner != "jest" || all.ConfigFile != "jest.config.js" {
		t.Errorf("--no-gitignore must detect jest.config.js; got %+v", all)
	}
}

// Defends an unreadable .gitignore: read as empty, it would count every file
// it was there to leave out, and exit 0. Root reads a mode-000 file, so there
// the case cannot be built.
func TestDiscoverTestsUnreadableGitignoreIsAnError(t *testing.T) {
	for _, tc := range []struct{ name, at string }{
		{"root", ".gitignore"},
		{"nested", filepath.Join("tests", ".gitignore")},
		{"e2e", filepath.Join("e2e", ".gitignore")},
		{"colocated", filepath.Join("src", ".gitignore")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := gitignoreProject(t, "", "tests/app.test.js", "e2e/login.spec.ts", "src/app.test.ts")
			locked := filepath.Join(dir, tc.at)
			if err := os.WriteFile(locked, []byte("*.test.js\n"), 0o000); err != nil {
				t.Fatal(err)
			}
			if _, err := os.ReadFile(locked); err == nil {
				t.Skip("running as a user that reads mode-000 files")
			}

			code, stdout, _ := runCLI(t, "discover-tests", "--path", dir)
			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			if !strings.HasPrefix(stdout, "error: true\n") || !strings.Contains(stdout, locked) {
				t.Errorf("want a TOON error naming %s on stdout, got %q", locked, stdout)
			}
			if strings.Contains(stdout, "unit_test_count") {
				t.Errorf("a failed run must not print counts: %s", stdout)
			}
		})
	}
}
