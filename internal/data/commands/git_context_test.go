package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestGitContextBasic(t *testing.T) {
	// Skip if git not available
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	// Create temp git repo
	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "REPOSITORY:") {
		t.Error("expected REPOSITORY in output")
	}
	if !strings.Contains(output, "BRANCH:") {
		t.Error("expected BRANCH in output")
	}
	if !strings.Contains(output, "STATUS:") {
		t.Error("expected STATUS in output")
	}
}

func TestGitContextJSON(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var ctx GitContext
	if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	if ctx.Repository.Root == "" {
		t.Error("expected repository root in JSON output")
	}
	if ctx.Branch.Current == "" {
		t.Error("expected branch in JSON output")
	}
}

func TestGitContextWithChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	// Create uncommitted file
	testFile := filepath.Join(tmpDir, "new-file.txt")
	if err := os.WriteFile(testFile, []byte("test content"), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var ctx GitContext
	if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	if ctx.Status.Clean {
		t.Error("expected status to be dirty with new file")
	}
	if ctx.Status.Untracked != 1 {
		t.Errorf("expected 1 untracked file, got: %d", ctx.Status.Untracked)
	}
}

// TestGitContextErrorUsesShownPath defends the error-path counterpart of
// git-context's relative repository paths and --absolute override.
func TestGitContextErrorUsesShownPath(t *testing.T) {
	dir := realTempDir(t)
	t.Chdir(dir)
	if err := os.Mkdir("not-repo", 0o755); err != nil {
		t.Fatal(err)
	}
	notRepo := filepath.Join(dir, "not-repo")

	for _, tc := range []struct {
		name  string
		flags []string
		want  string
	}{
		{name: "relative", want: "not a git repository: not-repo"},
		{name: "absolute", flags: []string{"--absolute"}, want: "not a git repository: " + notRepo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"git-context", "--path", "not-repo", "--plain"}, tc.flags...)
			code, stdout, _ := runCLI(t, args...)
			if code == 0 {
				t.Fatalf("a non-repository reported success: %s", stdout)
			}
			if !strings.Contains(stdout, tc.want) {
				t.Errorf("error must name %q; output: %s", tc.want, stdout)
			}
		})
	}
}

func TestGitContextNotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"--path", tmpDir})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for non-git directory")
	}
	if !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("expected 'not a git repository' error, got: %v", err)
	}
}

func TestGitContextInvalidDate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--since", "invalid-date"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for invalid date format")
	}
	if !strings.Contains(err.Error(), "invalid date format") {
		t.Errorf("expected 'invalid date format' error, got: %v", err)
	}
}

func TestGitContextMaxCommits(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepoWithCommits(t, tmpDir, 5)

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--max-commits", "3", "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var ctx GitContext
	if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	if len(ctx.Commits) > 3 {
		t.Errorf("expected max 3 commits, got: %d", len(ctx.Commits))
	}
}

func TestGitContextIncludeDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	// Create and modify a tracked file
	testFile := filepath.Join(tmpDir, "tracked.txt")
	if err := os.WriteFile(testFile, []byte("initial"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, tmpDir, "add", "tracked.txt")
	runGitCmd(t, tmpDir, "commit", "-m", "add tracked file")

	// Modify the file
	if err := os.WriteFile(testFile, []byte("modified"), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--include-diff", "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var ctx GitContext
	if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	if ctx.Diff == "" {
		t.Error("expected diff in output with --include-diff")
	}
}

func TestGitStatusParsing(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(t *testing.T, dir string)
		expected GitStatus
	}{
		{
			name:  "clean repo",
			setup: func(t *testing.T, dir string) {},
			expected: GitStatus{
				Clean: true,
			},
		},
		{
			name: "modified file",
			setup: func(t *testing.T, dir string) {
				// Create and commit a file
				f := filepath.Join(dir, "test.txt")
				os.WriteFile(f, []byte("initial"), 0644)
				runGitCmd(t, dir, "add", "test.txt")
				runGitCmd(t, dir, "commit", "-m", "add test")
				// Modify it
				os.WriteFile(f, []byte("modified"), 0644)
			},
			expected: GitStatus{
				Clean:    false,
				Modified: 1,
			},
		},
		{
			name: "untracked file",
			setup: func(t *testing.T, dir string) {
				f := filepath.Join(dir, "untracked.txt")
				os.WriteFile(f, []byte("content"), 0644)
			},
			expected: GitStatus{
				Clean:     false,
				Untracked: 1,
			},
		},
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			initGitRepo(t, tmpDir)
			tt.setup(t, tmpDir)

			status := getGitStatus(tmpDir)

			if status.Clean != tt.expected.Clean {
				t.Errorf("expected clean=%v, got clean=%v", tt.expected.Clean, status.Clean)
			}
			if status.Modified != tt.expected.Modified {
				t.Errorf("expected modified=%d, got modified=%d", tt.expected.Modified, status.Modified)
			}
			if status.Untracked != tt.expected.Untracked {
				t.Errorf("expected untracked=%d, got untracked=%d", tt.expected.Untracked, status.Untracked)
			}
		})
	}
}

// Helper functions

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	runGitCmd(t, dir, "init")
	runGitCmd(t, dir, "config", "user.email", "test@example.com")
	runGitCmd(t, dir, "config", "user.name", "Test User")

	// Create initial commit
	f := filepath.Join(dir, "README.md")
	os.WriteFile(f, []byte("# Test"), 0644)
	runGitCmd(t, dir, "add", "README.md")
	runGitCmd(t, dir, "commit", "-m", "Initial commit")
}

func initGitRepoWithCommits(t *testing.T, dir string, numCommits int) {
	t.Helper()
	runGitCmd(t, dir, "init")
	runGitCmd(t, dir, "config", "user.email", "test@example.com")
	runGitCmd(t, dir, "config", "user.name", "Test User")

	for i := 1; i <= numCommits; i++ {
		f := filepath.Join(dir, "file"+string(rune('0'+i))+".txt")
		os.WriteFile(f, []byte("content"), 0644)
		runGitCmd(t, dir, "add", ".")
		runGitCmd(t, dir, "commit", "-m", "Commit "+string(rune('0'+i)))
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2025-12-24T12:00:00", "GIT_COMMITTER_DATE=2025-12-24T12:00:00")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
}

// TestGitContextMinimalOutput tests minimal output mode
func TestGitContextMinimalOutput(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--min"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	// Minimal output should still have key information
	if !strings.Contains(output, "BRANCH:") {
		t.Errorf("minimal output should contain BRANCH:")
	}
}

// TestGitContextWithStagedChanges tests staged changes detection
func TestGitContextWithStagedChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	// Create and stage a file
	testFile := filepath.Join(tmpDir, "staged.txt")
	os.WriteFile(testFile, []byte("staged content"), 0644)
	runGitCmd(t, tmpDir, "add", "staged.txt")

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var ctx GitContext
	if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	if ctx.Status.Clean {
		t.Error("expected status to be dirty with staged file")
	}
	// Added files are detected (new staged files)
	if ctx.Status.Added != 1 {
		t.Errorf("expected 1 added file, got: %d", ctx.Status.Added)
	}
}

// TestGitContextWithDeletedFile tests deleted file detection
func TestGitContextWithDeletedFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	// Create, commit, and delete a file
	testFile := filepath.Join(tmpDir, "to_delete.txt")
	os.WriteFile(testFile, []byte("will be deleted"), 0644)
	runGitCmd(t, tmpDir, "add", "to_delete.txt")
	runGitCmd(t, tmpDir, "commit", "-m", "add file to delete")
	os.Remove(testFile)

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"--path", tmpDir, "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var ctx GitContext
	if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	if ctx.Status.Clean {
		t.Error("expected status to be dirty with deleted file")
	}
	if ctx.Status.Deleted != 1 {
		t.Errorf("expected 1 deleted file, got: %d", ctx.Status.Deleted)
	}
}

// TestGitContextSinceDate tests --since flag with valid date
func TestGitContextSinceDate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepoWithCommits(t, tmpDir, 3)

	cmd := newGitContextCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	// Use a date in the past to get all commits
	cmd.SetArgs([]string{"--path", tmpDir, "--since", "2020-01-01", "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var ctx GitContext
	if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	// Should have commits since the date
	if len(ctx.Commits) == 0 {
		t.Error("expected commits since 2020-01-01")
	}
}

// TestGitContextEmptyLists defends the empty-list contract (epic 24 T1): a
// repo with no matching commits and no remotes must carry commits and remotes
// as empty lists in TOON and --json, never drop them (omitempty) or encode
// them as null (a nil slice), and --plain must state both zero results. The
// gap was filed as TECH DEBT on EST-9160; this is its fix.
func TestGitContextEmptyLists(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir) // one commit dated 2025-12-24, no remotes

	// --since 2099-01-01 matches no commit, so both lists come back empty.
	run := func(extra ...string) string {
		t.Helper()
		args := append([]string{"git-context", "--path", tmpDir, "--since", "2099-01-01"}, extra...)
		code, stdout, stderr := runCLI(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v: exit %d, stderr %q; stdout:\n%s", args, code, stderr, stdout)
		}
		return stdout
	}

	t.Run("json", func(t *testing.T) {
		stdout := run("--json")
		var res struct {
			Commits []GitCommit `json:"commits"`
			Remotes []GitRemote `json:"remotes"`
		}
		if err := json.Unmarshal([]byte(stdout), &res); err != nil {
			t.Fatalf("parse: %v\n%s", err, stdout)
		}
		// A dropped key and a null both unmarshal to nil; only a real []
		// gives a non-nil slice of length zero.
		if res.Commits == nil || len(res.Commits) != 0 {
			t.Errorf("commits is absent or null, want an empty list:\n%s", stdout)
		}
		if res.Remotes == nil || len(res.Remotes) != 0 {
			t.Errorf("remotes is absent or null, want an empty list:\n%s", stdout)
		}
	})

	t.Run("toon", func(t *testing.T) {
		stdout := run()
		// TOON spells an empty list as key[0]: (or key[0]{cols}:). A
		// dropped key has no header; a nil slice prints null.
		for _, key := range []string{"commits", "remotes"} {
			if !toonEmpty(stdout, key) {
				t.Errorf("TOON lacks the empty list %q:\n%s", key, stdout)
			}
		}
	})

	t.Run("plain", func(t *testing.T) {
		stdout := run("--plain")
		for _, want := range []string{"COMMITS: 0", "REMOTES: no remotes configured"} {
			if !hasLine(stdout, want) {
				t.Errorf("--plain must print the line %q:\n%s", want, stdout)
			}
		}
	})
}

// TestParseGitRemotes defends the remotes list in git-context: each remote
// keeps its own fetch and push URL, the list comes back sorted by name (it
// was built from a map, so order changed run to run), and output with no
// remotes yields a non-nil empty list (epic 24: the remotes key must encode
// as [], never null), not an empty entry. The inputs are captured
// `git remote -v` output (git 2.47.3), tab between name and URL.
func TestParseGitRemotes(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   []GitRemote
	}{
		{
			name:   "ssh",
			output: "origin\tgit@github.com:samestrin/llm-data-axi.git (fetch)\norigin\tgit@github.com:samestrin/llm-data-axi.git (push)\n",
			want: []GitRemote{
				{Name: "origin", FetchURL: "git@github.com:samestrin/llm-data-axi.git", PushURL: "git@github.com:samestrin/llm-data-axi.git"},
			},
		},
		{
			name:   "https",
			output: "origin\thttps://github.com/samestrin/llm-data-axi.git (fetch)\norigin\thttps://github.com/samestrin/llm-data-axi.git (push)\n",
			want: []GitRemote{
				{Name: "origin", FetchURL: "https://github.com/samestrin/llm-data-axi.git", PushURL: "https://github.com/samestrin/llm-data-axi.git"},
			},
		},
		{
			// Added as https://github.com/... with url."git@github.com:".insteadOf
			// set; git prints the rewritten URL, so the parser sees the ssh form.
			name:   "insteadOf rewritten",
			output: "origin\tgit@github.com:samestrin/llm-data-axi.git (fetch)\norigin\tgit@github.com:samestrin/llm-data-axi.git (push)\n",
			want: []GitRemote{
				{Name: "origin", FetchURL: "git@github.com:samestrin/llm-data-axi.git", PushURL: "git@github.com:samestrin/llm-data-axi.git"},
			},
		},
		{
			// A separate push URL (git remote set-url --push) must not
			// overwrite the fetch URL.
			name:   "multiple remotes with a separate push URL",
			output: "backup\thttps://gitlab.com/x/y.git (fetch)\nbackup\thttps://gitlab.com/x/y.git (push)\norigin\tgit@github.com:samestrin/llm-data-axi.git (fetch)\norigin\tgit@github.com:samestrin/llm-data-axi.git (push)\nupstream\tgit@github.com:other/repo.git (fetch)\nupstream\thttps://example.com/push.git (push)\n",
			want: []GitRemote{
				{Name: "backup", FetchURL: "https://gitlab.com/x/y.git", PushURL: "https://gitlab.com/x/y.git"},
				{Name: "origin", FetchURL: "git@github.com:samestrin/llm-data-axi.git", PushURL: "git@github.com:samestrin/llm-data-axi.git"},
				{Name: "upstream", FetchURL: "git@github.com:other/repo.git", PushURL: "https://example.com/push.git"},
			},
		},
		{
			// git happens to print remotes in name order; the parser must
			// not depend on that, so this row feeds them out of order.
			name:   "multiple remotes out of order",
			output: "upstream\tgit@github.com:other/repo.git (fetch)\nupstream\tgit@github.com:other/repo.git (push)\nbackup\thttps://gitlab.com/x/y.git (fetch)\nbackup\thttps://gitlab.com/x/y.git (push)\norigin\tgit@github.com:samestrin/llm-data-axi.git (fetch)\norigin\tgit@github.com:samestrin/llm-data-axi.git (push)\n",
			want: []GitRemote{
				{Name: "backup", FetchURL: "https://gitlab.com/x/y.git", PushURL: "https://gitlab.com/x/y.git"},
				{Name: "origin", FetchURL: "git@github.com:samestrin/llm-data-axi.git", PushURL: "git@github.com:samestrin/llm-data-axi.git"},
				{Name: "upstream", FetchURL: "git@github.com:other/repo.git", PushURL: "git@github.com:other/repo.git"},
			},
		},
		{
			name:   "none",
			output: "",
			want:   []GitRemote{},
		},
		{
			// Lines that are not remote entries are skipped, not turned
			// into a remote with empty URLs.
			name:   "only unparseable lines",
			output: "warning: something odd\n\n",
			want:   []GitRemote{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseGitRemotes(tt.output)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseGitRemotes() =\n  %#v\nwant\n  %#v", got, tt.want)
			}
		})
	}
}

// TestGetGitRemotes defends the wiring around parseGitRemotes: a repo's
// remotes reach git-context, and a directory git rejects yields a non-nil
// empty list (epic 24) rather than an entry built from an error message.
func TestGetGitRemotes(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repo := t.TempDir()
	initGitRepo(t, repo)
	runGitCmd(t, repo, "remote", "add", "upstream", "https://example.com/upstream.git")
	runGitCmd(t, repo, "remote", "add", "origin", "git@example.com:me/repo.git")

	want := []GitRemote{
		{Name: "origin", FetchURL: "git@example.com:me/repo.git", PushURL: "git@example.com:me/repo.git"},
		{Name: "upstream", FetchURL: "https://example.com/upstream.git", PushURL: "https://example.com/upstream.git"},
	}
	if got := getGitRemotes(repo); !reflect.DeepEqual(got, want) {
		t.Errorf("getGitRemotes(repo) =\n  %#v\nwant\n  %#v", got, want)
	}

	// Stop git searching upward, so a temp dir inside some checkout is
	// still not a repository.
	notRepo := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(notRepo))
	if got := getGitRemotes(notRepo); got == nil || len(got) != 0 {
		t.Errorf("getGitRemotes(not a repo) = %#v, want a non-nil empty list", got)
	}
}

// TestGitContextFullDiffDefendsAXIPrinciple3 defends the 50,000-byte diff cut:
// its marker must name the complete byte size and the --full escape hatch, so
// a caller knows how much was omitted and how to retrieve it.
func TestGitContextFullDiffDefendsAXIPrinciple3(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)

	file := filepath.Join(tmpDir, "big.txt")
	base := strings.Repeat("b", 60_000)
	if err := os.WriteFile(file, []byte(base), 0644); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, tmpDir, "add", "big.txt")
	runGitCmd(t, tmpDir, "commit", "-m", "add big file")

	// Rewrite the whole file so the diff is ~120KB: 60k deletions, 60k additions.
	changed := strings.Repeat("c", 60_000)
	if err := os.WriteFile(file, []byte(changed), 0644); err != nil {
		t.Fatal(err)
	}

	run := func(extra ...string) GitContext {
		t.Helper()
		cmd := newGitContextCmd()
		buf := new(bytes.Buffer)
		cmd.SetOut(buf)
		cmd.SetArgs(append([]string{"--path", tmpDir, "--include-diff", "--json"}, extra...))
		if err := cmd.Execute(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var ctx GitContext
		if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
			t.Fatalf("parse JSON: %v\n%s", err, buf.String())
		}
		return ctx
	}

	truncated := run()
	if !strings.Contains(truncated.Diff, "diff truncated") {
		t.Errorf("expected the default diff to say it was truncated:\n%.200s", truncated.Diff)
	}
	if len(truncated.Diff) > 50_500 {
		t.Errorf("default diff was not cut at the limit: %d bytes", len(truncated.Diff))
	}

	full := run("--full")
	if len(full.Diff) <= 50_500 {
		t.Errorf("--full still returned a cut diff: %d bytes", len(full.Diff))
	}

	wantMarker := fmt.Sprintf("... (diff truncated, %d bytes; rerun with --full)", len(full.Diff))
	if !strings.HasSuffix(truncated.Diff, wantMarker) {
		t.Errorf("cut diff marker does not name its full size and --full:\n got: %.200s\nwant suffix: %s", truncated.Diff, wantMarker)
	}
}

// TestGitContextDiffCutKeepsUTF8Valid defends the 50,000-byte diff cut against
// splitting a multi-byte rune: it sliced at a raw byte index, so a diff whose
// 50,000th byte fell inside "é" emitted half a rune, which --json turned into
// U+FFFD and plain/--axi wrote out as invalid UTF-8. Same bug #33 fixed in
// truncate(), at the other cut site.
func TestGitContextDiffCutKeepsUTF8Valid(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmpDir := t.TempDir()
	initGitRepo(t, tmpDir)
	file := filepath.Join(tmpDir, "big.txt")
	// A short old line keeps the added line's content within the first 50,000
	// bytes of the diff, where the cut lands.
	if err := os.WriteFile(file, []byte("b\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, tmpDir, "add", "big.txt")
	runGitCmd(t, tmpDir, "commit", "-m", "add big file")

	rawDiff := func() string {
		t.Helper()
		cmd := exec.Command("git", "diff")
		cmd.Dir = tmpDir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git diff: %v", err)
		}
		return string(out)
	}

	// Probe with an all-ASCII rewrite to find where the added line's content
	// starts in the diff (the header carries blob hashes, so its length is not
	// a constant we can hard-code).
	if err := os.WriteFile(file, []byte(strings.Repeat("c", 60_000)), 0644); err != nil {
		t.Fatal(err)
	}
	probe := rawDiff()
	off := strings.Index(probe, "\n+c") + 2
	if off < 2 {
		t.Fatalf("could not locate the added line in the diff:\n%.200s", probe)
	}

	// Size the ASCII prefix so the first "é" (2 bytes) straddles byte 50,000:
	// its first byte lands at 49,999 and its second at 50,000.
	k := 50_000 - off - 1
	content := strings.Repeat("c", k) + strings.Repeat("é", 30_000) + "\n"
	if err := os.WriteFile(file, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	// Precondition: the raw diff really does straddle a rune at the cut, so a
	// pass below cannot be a setup that never exercised the bug.
	d := rawDiff()
	if len(d) <= 50_000 || utf8.RuneStart(d[50_000]) {
		t.Fatalf("setup does not straddle a rune at byte 50,000 (len=%d, off=%d)", len(d), off)
	}

	run := func(extra ...string) GitContext {
		t.Helper()
		cmd := newGitContextCmd()
		buf := new(bytes.Buffer)
		cmd.SetOut(buf)
		cmd.SetArgs(append([]string{"--path", tmpDir, "--include-diff", "--json"}, extra...))
		if err := cmd.Execute(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var ctx GitContext
		if err := json.Unmarshal(buf.Bytes(), &ctx); err != nil {
			t.Fatalf("parse JSON: %v\n%s", err, buf.String())
		}
		return ctx
	}

	cut := run()
	if !utf8.ValidString(cut.Diff) || strings.ContainsRune(cut.Diff, utf8.RuneError) {
		t.Errorf("diff cut split a rune at byte 50,000")
	}
	if !strings.Contains(cut.Diff, "diff truncated") {
		t.Errorf("cut diff lost its truncation marker:\n%.200s", cut.Diff)
	}

	full := run("--full")
	if !utf8.ValidString(full.Diff) || strings.ContainsRune(full.Diff, utf8.RuneError) {
		t.Errorf("--full diff is not valid UTF-8")
	}
}
