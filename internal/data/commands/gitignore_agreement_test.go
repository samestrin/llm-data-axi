package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gitignoreFixture builds a repository where every file holds "needle", so a
// search's matched files are its file list. Of those files the rule keeps
// keep.log (re-included by a negation) and sub/deep/c.go. It leaves out x.log
// (ignored), build/ (an ignored directory), .hidden (a dotfile), .git, whose
// HEAD also holds "needle", and sub/a.txt and sub/deep/b.txt, which
// sub/.gitignore ignores wherever the search starts.
func gitignoreFixture(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		".git/HEAD":      "needle\n",
		".gitignore":     "*.log\n!keep.log\nbuild/\n",
		".hidden":        "needle\n",
		"x.log":          "needle\n",
		"keep.log":       "needle\n",
		"build/z.go":     "needle\n",
		"sub/.gitignore": "*.txt\n",
		"sub/a.txt":      "needle\n",
		"sub/deep/b.txt": "needle\n",
		"sub/deep/c.go":  "needle\n",
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// runJSON runs the CLI with --json appended, fails the test unless it exits
// 0, and decodes stdout into v.
func runJSON(t *testing.T, v any, args ...string) {
	t.Helper()
	code, stdout, stderr := runCLI(t, append(args, "--json")...)
	if code != 0 {
		t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", args, code, stdout, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), v); err != nil {
		t.Fatalf("%v: stdout is not JSON: %v\n%s", args, err, stdout)
	}
}

type treeJSONEntry struct {
	Path  string          `json:"path"`
	Type  string          `json:"type"`
	Items []treeJSONEntry `json:"items"`
}

func treeFiles(entries []treeJSONEntry) []string {
	var files []string
	for _, e := range entries {
		if e.Type == "file" {
			files = append(files, e.Path)
		}
		files = append(files, treeFiles(e.Items)...)
	}
	return files
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// fileSets runs every search and directory command on "." from the working
// directory and returns each command's own file list or file count.
func fileSets(t *testing.T) (lists map[string][]string, counts map[string]int) {
	t.Helper()
	var grep struct {
		Matches []struct {
			File string `json:"file"`
		} `json:"matches"`
	}
	runJSON(t, &grep, "grep", "needle", ".")
	var grepFiles []string
	for _, m := range grep.Matches {
		grepFiles = append(grepFiles, m.File)
	}

	var multigrep struct {
		Results map[string]struct {
			FilesMatched []string `json:"files_matched"`
		} `json:"results"`
	}
	runJSON(t, &multigrep, "multigrep", "--path", ".", "--keywords", "needle", "--max-per-keyword", "100")

	var catfiles struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	runJSON(t, &catfiles, "catfiles", ".")
	var catfilesFiles []string
	for _, f := range catfiles.Files {
		catfilesFiles = append(catfilesFiles, f.Path)
	}

	var tree struct {
		Entries []treeJSONEntry `json:"entries"`
	}
	runJSON(t, &tree, "tree", "--path", ".")

	var stats struct {
		Files int `json:"files"`
	}
	runJSON(t, &stats, "stats", "--path", ".")

	var count struct {
		Count int `json:"count"`
	}
	runJSON(t, &count, "count", "--mode", "files", "-r", "--path", ".")

	lists = map[string][]string{
		"grep":      sorted(grepFiles),
		"multigrep": sorted(multigrep.Results["needle"].FilesMatched),
		"catfiles":  sorted(catfilesFiles),
		"tree":      sorted(treeFiles(tree.Entries)),
	}
	counts = map[string]int{"stats": stats.Files, "count": count.Count}
	return lists, counts
}

// Defends epic 35's one rule: multigrep searched x.log, which .gitignore
// ignores and grep skips, and count -r counted every file of .git, so the
// same tree had a different file set depending on the command asked. Every
// command must agree, from the repository root and from a subdirectory. It
// also defends epic 35 F1: no walk read a .gitignore below the search root,
// so sub/.gitignore left out sub/a.txt from sub and not from the root.
func TestSearchCommandsAgreeOnGitignoredFileSet(t *testing.T) {
	root := gitignoreFixture(t)
	for _, tc := range []struct {
		dir      string
		included []string
		excluded []string
	}{
		{".", []string{"keep.log", "sub/deep/c.go"}, []string{"x.log", "build/z.go", ".hidden", ".git/HEAD", "sub/a.txt", "sub/deep/b.txt"}},
		{"sub", []string{"deep/c.go"}, []string{"a.txt", "deep/b.txt"}},
	} {
		t.Run(tc.dir, func(t *testing.T) {
			t.Chdir(filepath.Join(root, tc.dir))
			lists, counts := fileSets(t)
			want := lists["grep"]
			for _, f := range tc.included {
				if !slices.Contains(want, f) {
					t.Errorf("grep files = %v, want %s among them", want, f)
				}
			}
			for _, f := range tc.excluded {
				if slices.Contains(want, f) {
					t.Errorf("grep files = %v, want %s left out", want, f)
				}
			}
			for name, files := range lists {
				if !slices.Equal(files, want) {
					t.Errorf("%s files = %v, grep files = %v", name, files, want)
				}
			}
			for name, n := range counts {
				if n != len(want) {
					t.Errorf("%s count = %d, want %d (the length of %v)", name, n, len(want), want)
				}
			}
		})
	}
}

// Defends --no-gitignore on multigrep: it is the root persistent flag, and
// multigrep accepted it and ignored it, so ignored, hidden and .git files
// stayed out with exit 0 and no word. Default-excluded directories are
// --no-exclude's, not this flag's.
func TestMultigrepNoGitignoreSearchesIgnoredHiddenAndGit(t *testing.T) {
	root := gitignoreFixture(t)
	t.Chdir(root)
	var got struct {
		Results map[string]struct {
			FilesMatched []string `json:"files_matched"`
		} `json:"results"`
	}
	runJSON(t, &got, "multigrep", "--path", ".", "--keywords", "needle", "--max-per-keyword", "100", "--no-gitignore")
	files := got.Results["needle"].FilesMatched
	for _, want := range []string{".git/HEAD", ".hidden", "x.log", "sub/deep/b.txt"} {
		if !slices.Contains(files, want) {
			t.Errorf("--no-gitignore must search %s, got %v", want, files)
		}
	}
}

// Defends --no-gitignore on count: accepted and ignored, as in multigrep.
// Without it .git, x.log, build/z.go and .hidden are out; with it every file
// is counted, .git included.
func TestCountNoGitignoreCountsEverything(t *testing.T) {
	root := gitignoreFixture(t)
	t.Chdir(root)
	var got struct {
		Count int `json:"count"`
	}
	runJSON(t, &got, "count", "--mode", "files", "-r", "--path", ".", "--no-gitignore")
	if got.Count != 10 {
		t.Errorf("count --no-gitignore = %d, want all 10 files of the fixture", got.Count)
	}
}

// Defends the owner's rule that naming .git as the search root still searches
// it: the .git skip is for a walk that meets it, not for an explicit target.
func TestMultigrepAndCountSearchGitWhenNamed(t *testing.T) {
	root := gitignoreFixture(t)
	t.Chdir(root)
	var mg struct {
		Results map[string]struct {
			FilesMatched []string `json:"files_matched"`
		} `json:"results"`
	}
	runJSON(t, &mg, "multigrep", "--path", ".git", "--keywords", "needle")
	if files := mg.Results["needle"].FilesMatched; !slices.Equal(files, []string{"HEAD"}) {
		t.Errorf("multigrep --path .git matched %v, want [HEAD]", files)
	}
	var count struct {
		Count int `json:"count"`
	}
	runJSON(t, &count, "count", "--mode", "files", "-r", "--path", ".git")
	if count.Count != 1 {
		t.Errorf("count --path .git = %d, want 1", count.Count)
	}
}

// Defends count's other modes against walking a different file set than
// files mode: lines and checkboxes read the same tree and must leave out the
// same ignored files.
func TestCountLinesAndCheckboxesFollowGitignore(t *testing.T) {
	root := gitignoreFixture(t)
	if err := os.WriteFile(filepath.Join(root, "x.md"), []byte("- [ ] ignored\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep.md"), []byte("- [x] kept\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\n!keep.log\nbuild/\nx.md\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Only the root's rules here: this test is about which modes read them.
	if err := os.Remove(filepath.Join(root, "sub", ".gitignore")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	for _, recursive := range []bool{false, true} {
		args := []string{"count", "--mode", "lines", "--path", "."}
		checkboxArgs := []string{"count", "--mode", "checkboxes", "--path", "."}
		// keep.log and keep.md from the root; sub/a.txt, sub/deep/b.txt and
		// sub/deep/c.go as well when recursive.
		wantLines := 2
		if recursive {
			args = append(args, "-r")
			checkboxArgs = append(checkboxArgs, "-r")
			wantLines = 5
		}
		var lines struct {
			Count int `json:"count"`
		}
		runJSON(t, &lines, args...)
		if lines.Count != wantLines {
			t.Errorf("%v = %d, want %d", args, lines.Count, wantLines)
		}
		var boxes struct {
			Count     int `json:"count"`
			Unchecked int `json:"unchecked"`
		}
		runJSON(t, &boxes, checkboxArgs...)
		if boxes.Count != 1 || boxes.Unchecked != 0 {
			t.Errorf("%v counted %+v, want only keep.md's checked box", checkboxArgs, boxes)
		}
	}
}

// Defends multigrep against discarding the .gitignore read error: an
// unreadable .gitignore would mean nothing is ignored, with exit 0.
func TestMultigrepUnreadableGitignoreIsAnError(t *testing.T) {
	dir, gitignorePath := unreadableGitignoreDir(t)
	code, stdout, _ := runCLI(t, "multigrep", "--path", dir, "--keywords", "needle", "--json")
	assertGitignoreError(t, code, stdout, gitignorePath)
}

// Defends count against the same: every mode reads the rule, so every mode
// fails on a .gitignore it cannot read.
func TestCountUnreadableGitignoreIsAnError(t *testing.T) {
	dir, gitignorePath := unreadableGitignoreDir(t)
	for _, mode := range []string{"files", "lines", "checkboxes"} {
		for _, extra := range [][]string{nil, {"-r"}} {
			args := append([]string{"count", "--mode", mode, "--path", dir, "--json"}, extra...)
			code, stdout, _ := runCLI(t, args...)
			if !strings.Contains(stdout, `"error"`) {
				t.Errorf("%v: want an error, got exit %d: %s", args, code, stdout)
				continue
			}
			assertGitignoreError(t, code, stdout, gitignorePath)
		}
	}
}

// Defends count's non-recursive files mode, which lists the directory with a
// glob rather than a walk: without the rule it counted x.log and .hidden
// beside keep.log.
func TestCountFilesWithoutRecursionFollowsGitignore(t *testing.T) {
	root := gitignoreFixture(t)
	t.Chdir(root)
	// The root holds .gitignore, .hidden, x.log and keep.log.
	for _, tc := range []struct {
		extra []string
		want  int
	}{{nil, 1}, {[]string{"--no-gitignore"}, 4}} {
		var got struct {
			Count int `json:"count"`
		}
		args := append([]string{"count", "--mode", "files", "--path", "."}, tc.extra...)
		runJSON(t, &got, args...)
		if got.Count != tc.want {
			t.Errorf("%v = %d, want %d", args, got.Count, tc.want)
		}
	}
}

// Defends count's recursive checkboxes mode against walking into .git: a
// markdown file there was counted as the project's own.
func TestCountCheckboxesSkipsGitUnlessNoGitignore(t *testing.T) {
	root := gitignoreFixture(t)
	for name, content := range map[string]string{".git/notes.md": "- [ ] git's\n", "keep.md": "- [x] kept\n"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	for _, tc := range []struct {
		extra     []string
		unchecked int
	}{{nil, 0}, {[]string{"--no-gitignore"}, 1}} {
		var got struct {
			Checked   int `json:"checked"`
			Unchecked int `json:"unchecked"`
		}
		args := append([]string{"count", "--mode", "checkboxes", "-r", "--path", "."}, tc.extra...)
		runJSON(t, &got, args...)
		if got.Checked != 1 || got.Unchecked != tc.unchecked {
			t.Errorf("%v counted %+v, want checked 1, unchecked %d", args, got, tc.unchecked)
		}
	}
}

// nestedGitignoreArgs is every directory command, in each form that reaches
// below the root, run on dir.
func nestedGitignoreArgs(dir string) [][]string {
	args := [][]string{
		{"grep", "needle", dir},
		{"catfiles", dir},
		{"tree", "--path", dir},
		{"stats", "--path", dir},
		{"multigrep", "--path", dir, "--keywords", "needle"},
	}
	for _, mode := range []string{"files", "lines", "checkboxes"} {
		args = append(args, []string{"count", "--mode", mode, "-r", "--path", dir})
	}
	// A pattern into sub lists it with a glob, not a walk.
	return append(args, []string{"count", "--mode", "files", "--pattern", "sub/*", "--path", dir})
}

// commandName names a run of nestedGitignoreArgs: the command, and the mode
// for count.
func commandName(args []string) string {
	if args[0] == "count" {
		return "count " + args[2] + " " + args[3]
	}
	return args[0]
}

// writeUnreadableGitignore writes a mode-000 .gitignore in dir and skips the
// test when the user running it can read the file anyway.
func writeUnreadableGitignore(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(path, []byte("*.txt\n"), 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0644) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("running as a user that reads mode-000 files")
	}
	return path
}

// Defends epic 35 F1's error path: once a walk reads the .gitignore of each
// directory it enters, one it cannot read is not an empty one. Going on would
// search everything it was there to leave out, with exit 0.
func TestNestedUnreadableGitignoreIsAnError(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("needle\n- [ ] a\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitignorePath := writeUnreadableGitignore(t, filepath.Join(dir, "sub"))
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range nestedGitignoreArgs(dir) {
		t.Run(commandName(args), func(t *testing.T) {
			code, stdout, _ := runCLI(t, append(args, "--json")...)
			assertGitignoreError(t, code, stdout, gitignorePath)
		})
	}
}

// Defends the other half of F1's rule: a directory the rules ignore is not
// entered, so its .gitignore is never read and cannot fail the run.
func TestGitignoreInIgnoredDirectoryIsNotRead(t *testing.T) {
	root := gitignoreFixture(t)
	writeUnreadableGitignore(t, filepath.Join(root, "build"))
	for _, args := range nestedGitignoreArgs(root) {
		t.Run(commandName(args), func(t *testing.T) {
			code, stdout, stderr := runCLI(t, append(args, "--json")...)
			if code != 0 {
				t.Errorf("exit %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			if strings.Contains(stdout, "build") {
				t.Errorf("build/ is ignored and must not appear: %s", stdout)
			}
		})
	}
}

// Defends count's non-recursive files mode against the same gap: a --pattern
// that reaches into sub lists sub's files with a glob rather than a walk, and
// counted sub/a.txt, which sub/.gitignore ignores.
func TestCountPatternBelowRootFollowsNestedGitignore(t *testing.T) {
	root := gitignoreFixture(t)
	t.Chdir(root)
	var got struct {
		Count int `json:"count"`
	}
	runJSON(t, &got, "count", "--mode", "files", "--pattern", "sub/*.txt", "--path", ".")
	if got.Count != 0 {
		t.Errorf("count --pattern sub/*.txt = %d, want 0: sub/.gitignore ignores *.txt", got.Count)
	}
}
