package commands

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Defends the release-gate round 2 dry-run finding: the set and multiset
// previews treated every os.Stat failure as though the file did not exist.
// A config file inside a directory the caller cannot search stat-fails with
// EACCES, which is not nonexistence, so a `set --dry-run` exited 0 with
// `old_value: null` and a `multiset --dry-run` substituted an empty
// document — successful previews of old state the command could not
// establish at all. A stat failure other than genuine nonexistence is now
// an error, in both preview paths.
func TestYAMLDryRunRefusesAStatItCannotRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX directory-search bits")
	}
	for _, args := range [][]string{
		{"yaml", "set", "a", "2", "--dry-run"},
		{"yaml", "multiset", "a", "2", "--dry-run"},
	} {
		t.Run(args[1], func(t *testing.T) {
			dir := realTempDir(t)
			file := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(file, []byte("a: 1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			// The file itself is readable; the directory refuses the
			// search permission a stat of the file needs, so the stat
			// fails with EACCES rather than IsNotExist.
			if err := os.Chmod(dir, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(dir, 0o755); err != nil {
					t.Errorf("restore directory permissions: %v", err)
				}
			})

			full := append([]string{args[0], args[1], "--file", file}, args[2:]...)
			code, stdout, stderr := runCLI(t, full...)
			if code == 0 {
				t.Fatalf("%v: exit 0, %q%q; a preview over a path it cannot stat must fail, not fabricate old state", full, stdout, stderr)
			}
			if !strings.Contains(stdout+stderr, "failed to stat config file") {
				t.Errorf("%v: the error must name the stat failure, got %q%q", full, stdout, stderr)
			}
			if strings.Contains(stdout, "old_value") || strings.Contains(stdout, "DRY RUN") {
				t.Errorf("%v: a refused dry run must not print a preview: %q", full, stdout)
			}
		})
	}
}

// Defends the other side of the same change: a file that genuinely does not
// exist still previews (with --create, whose write is suppressed by the dry
// run), because IsNotExist is the one stat failure an empty old state is
// the truth about.
func TestYAMLDryRunStillPreviewsAMissingFile(t *testing.T) {
	dir := realTempDir(t)
	file := filepath.Join(dir, "absent.yaml")
	code, stdout, stderr := runCLI(t, "yaml", "set", "--file", file, "--create", "a", "2", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run on a missing file: exit %d, %q%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, `"old_value": null`) {
		t.Errorf("dry-run on a missing file: want old_value null, got %q", stdout)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the dry run wrote the file: %v", err)
	}
}

// Defends the multiset half of the same branch: only set had a test that a
// genuinely absent file still previews, so the multiset dry-run's
// missing-file path (the one that substitutes an empty document) could
// regress to a refusal while the whole suite stayed green.
func TestYAMLMultisetDryRunStillPreviewsAMissingFile(t *testing.T) {
	dir := realTempDir(t)
	file := filepath.Join(dir, "absent.yaml")
	code, stdout, stderr := runCLI(t, "yaml", "multiset", "--file", file, "--create", "a", "2", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("multiset dry-run on a missing file: exit %d, %q%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, `"old_value": null`) {
		t.Errorf("multiset dry-run on a missing file: want old_value null, got %q", stdout)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the dry run wrote the file: %v", err)
	}
}
