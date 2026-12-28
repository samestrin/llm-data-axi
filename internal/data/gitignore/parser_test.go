package gitignore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNewParser verifies parser creation
func TestNewParser(t *testing.T) {
	// Create temp directory
	tmpDir := t.TempDir()

	parser, err := NewParser(tmpDir)
	if err != nil {
		t.Fatalf("NewParser failed: %v", err)
	}

	if parser == nil {
		t.Fatal("Parser should not be nil")
	}
}

// TestNewParserWithGitignore verifies parser loads .gitignore
func TestNewParserWithGitignore(t *testing.T) {
	tmpDir := t.TempDir()

	// Create .gitignore
	gitignore := filepath.Join(tmpDir, ".gitignore")
	err := os.WriteFile(gitignore, []byte("*.log\nnode_modules/\n"), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, err := NewParser(tmpDir)
	if err != nil {
		t.Fatalf("NewParser failed: %v", err)
	}

	// Test .log file is ignored
	logFile := filepath.Join(tmpDir, "debug.log")
	if !parser.IsIgnored(logFile) {
		t.Error("*.log pattern should match debug.log")
	}
}

// TestIsIgnoredExtensionPattern tests *.ext patterns
func TestIsIgnoredExtensionPattern(t *testing.T) {
	tmpDir := t.TempDir()

	// Create .gitignore with extension pattern
	err := os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte("*.log\n"), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, _ := NewParser(tmpDir)

	tests := []struct {
		name     string
		path     string
		expected bool
	}{
		{"matches .log", "debug.log", true},
		{"matches nested .log", "logs/error.log", true},
		{"does not match .txt", "readme.txt", false},
		{"does not match .logger", "app.logger", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fullPath := filepath.Join(tmpDir, tt.path)
			result := parser.IsIgnored(fullPath)
			if result != tt.expected {
				t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, result, tt.expected)
			}
		})
	}
}

// TestIsIgnoredDirectoryPattern tests dir/ patterns
func TestIsIgnoredDirectoryPattern(t *testing.T) {
	tmpDir := t.TempDir()

	err := os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte("node_modules/\n"), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, _ := NewParser(tmpDir)

	tests := []struct {
		name     string
		path     string
		expected bool
	}{
		{"matches directory", "node_modules", true},
		{"matches file in directory", "node_modules/package.json", true},
		{"does not match similar name", "my_node_modules", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fullPath := filepath.Join(tmpDir, tt.path)
			result := parser.IsIgnored(fullPath)
			if result != tt.expected {
				t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, result, tt.expected)
			}
		})
	}
}

// TestIsIgnoredNoGitignore tests behavior when no .gitignore exists
func TestIsIgnoredNoGitignore(t *testing.T) {
	tmpDir := t.TempDir()

	parser, _ := NewParser(tmpDir)

	// Without .gitignore, nothing should be ignored
	testFile := filepath.Join(tmpDir, "test.log")
	if parser.IsIgnored(testFile) {
		t.Error("With no .gitignore, nothing should be ignored")
	}
}

// TestIsIgnoredCommentLines tests that comments are ignored
func TestIsIgnoredCommentLines(t *testing.T) {
	tmpDir := t.TempDir()

	// .gitignore with comments
	content := `# This is a comment
*.log
# Another comment
*.tmp
`
	err := os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte(content), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, _ := NewParser(tmpDir)

	// .log and .tmp should be ignored, but comment text should not affect matching
	if !parser.IsIgnored(filepath.Join(tmpDir, "test.log")) {
		t.Error("*.log should be matched")
	}
	if !parser.IsIgnored(filepath.Join(tmpDir, "test.tmp")) {
		t.Error("*.tmp should be matched")
	}
}

// TestIsIgnoredOutsideRoot tests paths outside root directory
func TestIsIgnoredOutsideRoot(t *testing.T) {
	tmpDir := t.TempDir()

	err := os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte("*.log\n"), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, _ := NewParser(tmpDir)

	// Path outside root should not be ignored
	outsidePath := "/some/other/path/debug.log"
	if parser.IsIgnored(outsidePath) {
		t.Error("Paths outside root should not be ignored")
	}
}

// TestParserAbsolutePathResolution tests that parser handles relative and absolute paths
func TestParserAbsolutePathResolution(t *testing.T) {
	tmpDir := t.TempDir()

	err := os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte("*.log\n"), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, _ := NewParser(tmpDir)

	// Absolute path should work
	absPath := filepath.Join(tmpDir, "error.log")
	if !parser.IsIgnored(absPath) {
		t.Error("Absolute path with matching pattern should be ignored")
	}
}

// TestRootPath tests that RootPath returns the correct path
func TestRootPath(t *testing.T) {
	tmpDir := t.TempDir()

	parser, err := NewParser(tmpDir)
	if err != nil {
		t.Fatalf("NewParser failed: %v", err)
	}

	if parser.RootPath() != tmpDir {
		t.Errorf("RootPath() = %q, want %q", parser.RootPath(), tmpDir)
	}
}

// TestIsIgnoredNegationPattern tests negation patterns (!)
func TestIsIgnoredNegationPattern(t *testing.T) {
	tmpDir := t.TempDir()

	// Create .gitignore with negation pattern
	content := `*.log
!important.log
`
	err := os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte(content), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, _ := NewParser(tmpDir)

	tests := []struct {
		name     string
		path     string
		expected bool
	}{
		{"matches .log", "debug.log", true},
		{"negation should not ignore", "important.log", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fullPath := filepath.Join(tmpDir, tt.path)
			result := parser.IsIgnored(fullPath)
			if result != tt.expected {
				t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, result, tt.expected)
			}
		})
	}
}

// TestIsIgnoredDoubleStarPattern tests **/ patterns
func TestIsIgnoredDoubleStarPattern(t *testing.T) {
	tmpDir := t.TempDir()

	content := `**/secret/**
`
	err := os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte(content), 0644)
	if err != nil {
		t.Fatalf("Failed to create .gitignore: %v", err)
	}

	parser, _ := NewParser(tmpDir)

	tests := []struct {
		name     string
		path     string
		expected bool
	}{
		{"matches nested secret", "a/b/secret/file.txt", true},
		{"matches secret at root", "secret/file.txt", true},
		{"does not match partial", "secrets/file.txt", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fullPath := filepath.Join(tmpDir, tt.path)
			result := parser.IsIgnored(fullPath)
			if result != tt.expected {
				t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, result, tt.expected)
			}
		})
	}
}

func newFixtureRepository(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("resolve fixture repository path: %v", err)
	}

	cmd := exec.Command("git", "init", "--quiet", root)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init fixture repository: %v: %s", err, output)
	}

	return root
}

func writeFixtureFile(t *testing.T, root, name, content string) string {
	t.Helper()

	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("create fixture directory for %s: %v", name, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write fixture file %s: %v", name, err)
	}
	return path
}

// TestParserNestedGitignoreAndNegation defends repository-wide ignore rules: deeper files apply only to their subtree and later negations re-include matches.
func TestParserNestedGitignoreAndNegation(t *testing.T) {
	root := newFixtureRepository(t)
	writeFixtureFile(t, root, ".gitignore", "*.log\n!keep.log\n")
	writeFixtureFile(t, root, "sub/.gitignore", "*.txt\n")
	writeFixtureFile(t, root, "debug.log", "ignored\n")
	keepLog := writeFixtureFile(t, root, "keep.log", "kept\n")
	nestedFile := writeFixtureFile(t, root, "sub/deep/ignored.txt", "ignored\n")
	nestedGoFile := writeFixtureFile(t, root, "sub/deep/kept.go", "kept\n")
	outsideSubtree := writeFixtureFile(t, root, "other/kept.txt", "kept\n")

	parser, err := NewParser(root)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", root, err)
	}
	for _, dir := range []string{"sub", "sub/deep"} {
		if err := parser.LoadDir(filepath.Join(root, filepath.FromSlash(dir))); err != nil {
			t.Fatalf("LoadDir(%q): %v", dir, err)
		}
	}

	tests := []struct {
		name string
		path string
		want bool
	}{
		{"root ignore still applies", filepath.Join(root, "debug.log"), true},
		{"root negation re-includes file", keepLog, false},
		{"nested ignore applies in deeper directory", nestedFile, true},
		{"nested ignore leaves other extensions visible", nestedGoFile, false},
		{"nested ignore does not leak outside subtree", outsideSubtree, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parser.IsIgnored(tt.path); got != tt.want {
				t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// TestParserFromSubdirectoryUsesRepositoryRules defends consistent results when a search starts below the repository root.
func TestParserFromSubdirectoryUsesRepositoryRules(t *testing.T) {
	root := newFixtureRepository(t)
	writeFixtureFile(t, root, ".gitignore", "*.log\n!keep.log\n")
	subdir := filepath.Join(root, "sub")
	writeFixtureFile(t, root, "sub/.gitignore", "*.txt\n")
	ignoredLog := writeFixtureFile(t, root, "sub/debug.log", "ignored\n")
	keptLog := writeFixtureFile(t, root, "sub/keep.log", "kept\n")
	ignoredText := writeFixtureFile(t, root, "sub/ignored.txt", "ignored\n")

	parser, err := NewParser(subdir)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", subdir, err)
	}
	if got := parser.RootPath(); got != root {
		t.Errorf("RootPath() = %q, want repository root %q", got, root)
	}

	for _, tt := range []struct {
		path string
		want bool
	}{
		{ignoredLog, true},
		{keptLog, false},
		{ignoredText, true},
	} {
		if got := parser.IsIgnored(tt.path); got != tt.want {
			t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

// TestNewParserUnreadableGitignore defends the command's ability to fail instead of silently treating an unreadable ignore file as empty.
func TestNewParserUnreadableGitignore(t *testing.T) {
	root := newFixtureRepository(t)
	gitignorePath := filepath.Join(root, ".gitignore")
	if err := os.Mkdir(gitignorePath, 0755); err != nil {
		t.Fatalf("create unreadable .gitignore fixture: %v", err)
	}

	parser, err := NewParser(root)
	if err == nil {
		t.Fatalf("NewParser(%q) = %#v, nil error; want unreadable .gitignore error", root, parser)
	}
	if !strings.Contains(err.Error(), gitignorePath) {
		t.Errorf("NewParser error = %q, want path %q", err, gitignorePath)
	}
}

// TestLoadDirUnreadableGitignore defends per-directory loading against silently ignoring everything after a nested read failure.
func TestLoadDirUnreadableGitignore(t *testing.T) {
	root := newFixtureRepository(t)
	subdir := filepath.Join(root, "sub")
	if err := os.MkdirAll(filepath.Join(subdir, ".gitignore"), 0755); err != nil {
		t.Fatalf("create unreadable nested .gitignore fixture: %v", err)
	}

	parser, err := NewParser(root)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", root, err)
	}
	if err := parser.LoadDir(subdir); err == nil {
		t.Fatalf("LoadDir(%q) returned nil, want unreadable .gitignore error", subdir)
	} else if want := filepath.Join(subdir, ".gitignore"); !strings.Contains(err.Error(), want) {
		t.Errorf("LoadDir error = %q, want path %q", err, want)
	}
}

// TestParserGitFileRoot defends worktree and submodule discovery when .git is a file rather than a directory.
func TestParserGitFileRoot(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("resolve fixture repository path: %v", err)
	}
	writeFixtureFile(t, root, ".git", "gitdir: /elsewhere\n")
	writeFixtureFile(t, root, ".gitignore", "*.log\n")
	subdir := filepath.Join(root, "sub")
	ignoredLog := writeFixtureFile(t, root, "sub/debug.log", "ignored\n")

	parser, err := NewParser(subdir)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", subdir, err)
	}
	if got := parser.RootPath(); got != root {
		t.Errorf("RootPath() = %q, want repository root %q", got, root)
	}
	if !parser.IsIgnored(ignoredLog) {
		t.Error("repository .gitignore should apply when .git is a file")
	}
}

// TestParserDirectoryNegationKeepsFilesIgnored defends against a directory-only negation un-ignoring regular files: with `*` then `!*/`, git re-includes directories but still ignores every file.
func TestParserDirectoryNegationKeepsFilesIgnored(t *testing.T) {
	root := newFixtureRepository(t)
	writeFixtureFile(t, root, ".gitignore", "*\n!*/\n")
	topFile := writeFixtureFile(t, root, "notes.txt", "ignored\n")
	nestedFile := writeFixtureFile(t, root, "sub/keep.txt", "ignored\n")
	subdir := filepath.Join(root, "sub")

	parser, err := NewParser(root)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", root, err)
	}

	for _, tt := range []struct {
		name string
		path string
		want bool
	}{
		{"top-level file stays ignored", topFile, true},
		{"file in re-included directory stays ignored", nestedFile, true},
		{"directory is re-included", subdir, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := parser.IsIgnored(tt.path); got != tt.want {
				t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// TestParserDirectoryPatternMatchesDirectoriesOnly defends git's directory-only rule: `build/` ignores a build directory and everything in it, never a file named build.
func TestParserDirectoryPatternMatchesDirectoriesOnly(t *testing.T) {
	root := newFixtureRepository(t)
	writeFixtureFile(t, root, ".gitignore", "build/\n")
	insideDir := writeFixtureFile(t, root, "build/out.txt", "ignored\n")
	sameNameFile := writeFixtureFile(t, root, "sub/build", "kept\n")

	parser, err := NewParser(root)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", root, err)
	}

	for _, tt := range []struct {
		name string
		path string
		want bool
	}{
		{"directory is ignored", filepath.Join(root, "build"), true},
		{"file inside ignored directory is ignored", insideDir, true},
		{"file with the directory's name is kept", sameNameFile, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := parser.IsIgnored(tt.path); got != tt.want {
				t.Errorf("IsIgnored(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// TestParserDeeperNegationOverridesRoot defends last-match-wins behavior across separate ignore files.
func TestParserDeeperNegationOverridesRoot(t *testing.T) {
	root := newFixtureRepository(t)
	writeFixtureFile(t, root, ".gitignore", "*.log\n")
	writeFixtureFile(t, root, "sub/.gitignore", "!keep.log\n")
	keptLog := writeFixtureFile(t, root, "sub/keep.log", "kept\n")
	ignoredLog := writeFixtureFile(t, root, "sub/debug.log", "ignored\n")

	parser, err := NewParser(root)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", root, err)
	}
	if err := parser.LoadDir(filepath.Join(root, "sub")); err != nil {
		t.Fatalf("LoadDir(sub): %v", err)
	}
	if parser.IsIgnored(keptLog) {
		t.Error("deeper negation should re-include a file ignored at the repository root")
	}
	if !parser.IsIgnored(ignoredLog) {
		t.Error("deeper negation should not cancel the root rule for other files")
	}
}

// TestEnterDirReadsNestedRulesAndSkipsIgnoredDirectories defends epic 35 F1:
// a walk reads each directory's .gitignore as it enters it, except in a
// directory the rules already ignore, which git never enters either. The
// ignored directory's .gitignore is itself a directory, so reading it fails.
func TestEnterDirReadsNestedRulesAndSkipsIgnoredDirectories(t *testing.T) {
	root := newFixtureRepository(t)
	writeFixtureFile(t, root, ".gitignore", "build/\n")
	writeFixtureFile(t, root, "sub/.gitignore", "*.txt\n")
	if err := os.MkdirAll(filepath.Join(root, "build", ".gitignore"), 0755); err != nil {
		t.Fatal(err)
	}

	parser, err := NewParser(root)
	if err != nil {
		t.Fatalf("NewParser(%q): %v", root, err)
	}
	if parser.IsIgnored(filepath.Join(root, "sub", "a.txt")) {
		t.Fatal("sub/.gitignore applied before the walk entered sub")
	}
	if err := parser.EnterDir(filepath.Join(root, "sub")); err != nil {
		t.Fatalf("EnterDir(sub): %v", err)
	}
	if !parser.IsIgnored(filepath.Join(root, "sub", "a.txt")) {
		t.Error("sub/a.txt not ignored after entering sub")
	}
	if err := parser.EnterDir(filepath.Join(root, "build")); err != nil {
		t.Errorf("EnterDir(build) read the .gitignore of an ignored directory: %v", err)
	}
}

// Defends Git's trailing-** owner boundary: contents rules never ignore their
// owner, and the directory-only spelling ignores directories below the owner
// without ignoring files directly inside it.
func TestParserTrailingDoubleStarOwnerRules(t *testing.T) {
	type pathCase struct {
		name  string
		want  bool
		isDir bool
	}
	for _, tc := range []struct {
		name       string
		pattern    string
		owner      string
		ownerIsDir bool
		paths      []pathCase
	}{
		{name: "file owner", pattern: "foo/**\n", owner: "foo", paths: []pathCase{{name: "foobar", want: false}}},
		{name: "directory owner", pattern: "foo/**\n", owner: "foo", ownerIsDir: true, paths: []pathCase{{name: "foo/bar.txt", want: true}, {name: "foo/sub", want: true, isDir: true}, {name: "foo/sub/deep.txt", want: true}, {name: "foobar/keep.txt", want: false}}},
		{name: "directory-only contents", pattern: "foo/**/\n", owner: "foo", ownerIsDir: true, paths: []pathCase{{name: "foo/bar.txt", want: false}, {name: "foo/sub", want: true, isDir: true}, {name: "foo/sub/deep.txt", want: true}, {name: "foobar/keep.txt", want: false}}},
		{name: "slash-containing file owner", pattern: "nested/foo/**\n", owner: "nested/foo", paths: []pathCase{{name: "other/nested/foo", want: false}}},
		{name: "leading double-star file owner", pattern: "**/build/**\n", owner: "build", paths: []pathCase{{name: "a/build", want: false}, {name: "builder", want: false}}},
		{name: "leading double-star directory owner", pattern: "**/build/**\n", owner: "a/build", ownerIsDir: true, paths: []pathCase{{name: "a/build/root.txt", want: true}, {name: "a/build/sub", want: true, isDir: true}, {name: "a/builder/keep.txt", want: false}}},
		{name: "nested recursive contents", pattern: "a/**/**\n", owner: "a", ownerIsDir: true, paths: []pathCase{{name: "a/file.txt", want: true}, {name: "a/sub", want: true, isDir: true}, {name: "root.txt", want: false}}},
		{name: "nested recursive directory-only contents", pattern: "a/**/**/\n", owner: "a", ownerIsDir: true, paths: []pathCase{{name: "a/file.txt", want: false}, {name: "a/sub", want: true, isDir: true}, {name: "root.txt", want: false}}},
		{name: "owner name below outer owner", pattern: "**/build/**\n", owner: "build", ownerIsDir: true, paths: []pathCase{{name: "build/build", want: true}}},
		{name: "owner name below nested outer owner", pattern: "**/build/**\n", owner: "a/build", ownerIsDir: true, paths: []pathCase{{name: "a/build/build", want: true}}},
		{name: "owner name below recursive middle owner", pattern: "a/**/b/**\n", owner: "a/b", ownerIsDir: true, paths: []pathCase{{name: "a/b/b", want: true}}},
		{name: "directory-only owner name below outer owner", pattern: "**/build/**/\n", owner: "build", ownerIsDir: true, paths: []pathCase{{name: "build/build", want: true, isDir: true}, {name: "build/build/x", want: true}}},
		{name: "star owner with nested path", pattern: "**/*/**\n", owner: "a", ownerIsDir: true, paths: []pathCase{{name: "a/b", want: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newFixtureRepository(t)
			writeFixtureFile(t, root, ".gitignore", tc.pattern)
			owner := filepath.Join(root, filepath.FromSlash(tc.owner))
			if tc.ownerIsDir {
				if err := os.MkdirAll(owner, 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFixtureFile(t, root, tc.owner, "needle\n")
			}
			for _, path := range tc.paths {
				if path.isDir {
					if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(path.name)), 0o755); err != nil {
						t.Fatal(err)
					}
				} else {
					writeFixtureFile(t, root, path.name, "needle\n")
				}
			}

			parser, err := NewParser(root)
			if err != nil {
				t.Fatalf("NewParser(%q): %v", root, err)
			}
			if parser.IsIgnored(owner) {
				t.Errorf("IsIgnored(owner %q) = true, want false", tc.owner)
			}
			for _, path := range tc.paths {
				if got := parser.IsIgnored(filepath.Join(root, filepath.FromSlash(path.name))); got != path.want {
					t.Errorf("IsIgnored(%q) = %v, want %v", path.name, got, path.want)
				}
			}
		})
	}
}

// Defends the two syntax translations independently: go-gitignore needs ? in
// regexp form and drops the escape before a literal ?, while path.Match must
// retain the original single-character and escaped spellings.
func TestNormalizeGitGlobSyntax(t *testing.T) {
	for _, tc := range []struct {
		name     string
		input    string
		library  string
		pathForm string
	}{
		{name: "plain", input: "file.txt", library: "file.txt", pathForm: "file.txt"},
		{name: "question mark", input: "file?.txt", library: "file[^/].txt", pathForm: "file?.txt"},
		{name: "negated class", input: "file[!a].txt", library: "file[^a].txt", pathForm: "file[^a].txt"},
		{name: "question mark class", input: "file[?].txt", library: "file[?].txt", pathForm: "file[?].txt"},
		{name: "question mark in class", input: "file[a?].txt", library: "file[a?].txt", pathForm: "file[a?].txt"},
		{name: "question mark after class", input: "file[?]?.txt", library: "file[?][^/].txt", pathForm: "file[?]?.txt"},
		{name: "nested negation opener", input: "file[a[!b].txt", library: "file[a[!b].txt", pathForm: "file[a[!b].txt"},
		{name: "negated question mark class", input: "file[!?].txt", library: "file[^?].txt", pathForm: "file[^?].txt"},
		{name: "escaped question mark", input: `file\?.txt`, library: "file?.txt", pathForm: `file\?.txt`},
		{name: "escaped dot", input: `config\.local\.yaml`, library: "config.local.yaml", pathForm: `config\.local\.yaml`},
		{name: "escaped star", input: `file\*.txt`, library: `file\*.txt`, pathForm: `file\*.txt`},
		{name: "trailing backslash", input: `file\`, library: `file\`, pathForm: `file\`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeGitGlob(tc.input); got != tc.library {
				t.Errorf("library form = %q, want %q", got, tc.library)
			}
			if got := normalizeGitGlobForPath(tc.input); got != tc.pathForm {
				t.Errorf("path.Match form = %q, want %q", got, tc.pathForm)
			}
		})
	}
}

// Defends explicitly named ignored roots: startup loads only rules through the
// first ignored ancestor, never .gitignore entries below that boundary.
func TestNewParserDoesNotReadBelowIgnoredAncestor(t *testing.T) {
	root := newFixtureRepository(t)
	writeFixtureFile(t, root, ".gitignore", "build/\n")
	if err := os.MkdirAll(filepath.Join(root, "build", ".gitignore"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "build", "sub"), 0755); err != nil {
		t.Fatal(err)
	}

	parser, err := NewParser(filepath.Join(root, "build", "sub"))
	if err != nil {
		t.Fatalf("NewParser below an ignored ancestor: %v", err)
	}
	if !parser.IsIgnored(filepath.Join(root, "build", "sub", "file.txt")) {
		t.Error("file below the ignored ancestor must remain ignored")
	}
}
