package demo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const renderScript = "../../docs/demo/render.sh"

// These tests defend docs/demo/render.sh. A demo GIF once shipped rendered in
// vhs's serif fallback, because the tape sets FontFamily "JetBrains Mono" but
// nothing checked the font was present before a render — vhs reports no error
// and exits 0 when it falls back. So the script must stop the render itself:
// exit non-zero, with a message naming what is missing, before vhs is invoked.
// vhs never really runs here. Every tool is a stub, and the vhs stub leaves a
// marker file: an absent marker is the proof the render never started, which
// is what keeps a real render out of CI.

// stubDir is a directory of stub executables that shadows the real tools on
// PATH. fcList is the output of the fc-list stub, with nil meaning fc-list
// itself is not installed; missing is the set of tools whose stubs are left
// out, simulating a tool that is not on PATH.
type stubDir struct {
	dir        string
	marker     string
	makeMarker string
}

// writeStub writes one executable stub.
func writeStub(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("cannot write the %s stub: %v", name, err)
	}
}

// prepareStubs builds the stub directory for one render.sh run. fcList is what
// the fc-list stub prints; nil means fc-list is not installed. missing names
// recording tools (vhs, ttyd, ffmpeg) whose stubs are left off the PATH.
// Removing a stub that was never written is an error, so a misspelled name
// fails the test instead of quietly leaving the tool installed.
func prepareStubs(t *testing.T, fcList []string, missing ...string) stubDir {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	st := stubDir{dir: bin, marker: filepath.Join(dir, "vhs-was-called"), makeMarker: filepath.Join(dir, "make-was-called")}
	// The vhs stub records that it ran: the whole point of these tests is that
	// a failing preflight never reaches it.
	writeStub(t, bin, "vhs", "#!/bin/sh\necho \"vhs $*\" > \"$VHS_MARKER\"\nexit 0\n")
	writeStub(t, bin, "ttyd", "#!/bin/sh\nexit 0\n")
	writeStub(t, bin, "ffmpeg", "#!/bin/sh\nexit 0\n")
	// make is stubbed too, so the success-path test can run the whole script
	// with the real Makefile never invoked: the test PATH carries no Go
	// toolchain, and a real `make build` would fail there for a reason that
	// has nothing to do with what these tests defend. Every preflight failure
	// happens before make runs, so stubbing it changes nothing for them.
	writeStub(t, bin, "make", "#!/bin/sh\necho \"make $*\" > \"$MAKE_MARKER\"\nexit 0\n")
	if fcList != nil {
		writeStub(t, bin, "fc-list", "#!/bin/sh\ncat <<'EOF'\n"+strings.Join(fcList, "\n")+"\nEOF\n")
	}
	for _, name := range missing {
		if err := os.Remove(filepath.Join(bin, name)); err != nil {
			t.Fatalf("cannot remove the %s stub: %v", name, err)
		}
	}
	return st
}

// runRenderScript runs the script with only the stubs and a private directory
// of the five host tools the script and stubs need. Host /usr/bin and /bin stay
// off PATH: otherwise removing a vhs, ttyd, ffmpeg or fc-list stub could find
// the real installed tool and make the missing-tool test exercise the wrong
// binary. The working directory is outside the repository, so the script still
// has to find the root itself as the release checklist requires.
func runRenderScript(t *testing.T, st stubDir) (string, error) {
	t.Helper()
	script, err := filepath.Abs(renderScript)
	if err != nil {
		t.Fatal(err)
	}
	tools := filepath.Join(filepath.Dir(st.dir), "host-tools")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bash", "dirname", "tr", "grep", "cat"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("test host has no %s: %v", name, err)
		}
		if err := os.Symlink(path, filepath.Join(tools, name)); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", script)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{
		"PATH=" + st.dir + string(os.PathListSeparator) + tools,
		"VHS_MARKER=" + st.marker,
		"MAKE_MARKER=" + st.makeMarker,
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// vhsRan reports whether the vhs stub was invoked during a render.sh run.
func vhsRan(t *testing.T, st stubDir) bool {
	t.Helper()
	_, err := os.Stat(st.marker)
	return err == nil
}

// The bug this file exists for: fontconfig is installed and lists fonts, but
// not JetBrains Mono. vhs would silently render in its serif fallback and exit
// 0; render.sh must exit non-zero, name the font, and never start vhs.
func TestRenderScriptRefusesWhenJetBrainsMonoIsMissing(t *testing.T) {
	st := prepareStubs(t, []string{"DejaVu Sans", "FreeSerif"})
	out, err := runRenderScript(t, st)
	if err == nil {
		t.Fatalf("render.sh exited 0 without JetBrains Mono installed; vhs would have recorded its serif fallback:\n%s", out)
	}
	if !strings.Contains(out, "JetBrains Mono") {
		t.Errorf("render.sh does not name the missing font:\n%s", out)
	}
	if vhsRan(t, st) {
		t.Errorf("render.sh invoked vhs without the font installed; the render must stop before vhs")
	}
}

// A font that only shares the name prefix is not the font the tape sets, and
// matching it would pass the check while vhs still resolves different metrics.
func TestRenderScriptRefusesWhenOnlyASimilarFontIsInstalled(t *testing.T) {
	st := prepareStubs(t, []string{"JetBrains Mono ExtraBold"})
	out, err := runRenderScript(t, st)
	if err == nil {
		t.Fatalf("render.sh exited 0 with only a JetBrains Mono variant installed:\n%s", out)
	}
	if !strings.Contains(out, "JetBrains Mono") {
		t.Errorf("render.sh does not name the missing font:\n%s", out)
	}
	if vhsRan(t, st) {
		t.Errorf("render.sh invoked vhs without the exact family installed")
	}
}

// fc-list itself missing from PATH is a failure too, not a pass: without it
// the font cannot be checked, and an unchecked render is the bug.
func TestRenderScriptRefusesWhenFcListIsMissing(t *testing.T) {
	st := prepareStubs(t, nil)
	out, err := runRenderScript(t, st)
	if err == nil {
		t.Fatalf("render.sh exited 0 without fc-list on PATH:\n%s", out)
	}
	if !strings.Contains(out, "fc-list") {
		t.Errorf("render.sh does not name the missing fc-list:\n%s", out)
	}
	if vhsRan(t, st) {
		t.Errorf("render.sh invoked vhs without a way to check the font")
	}
}

// The recording tools are checked as well: a render without vhs, ttyd or ffmpeg
// cannot produce the GIF, and each must be named when it is missing.
func TestRenderScriptRefusesWhenARecordingToolIsMissing(t *testing.T) {
	for _, tool := range []string{"vhs", "ttyd", "ffmpeg"} {
		t.Run(tool, func(t *testing.T) {
			st := prepareStubs(t, []string{"JetBrains Mono"}, tool)
			out, err := runRenderScript(t, st)
			if err == nil {
				t.Fatalf("render.sh exited 0 without %s on PATH:\n%s", tool, out)
			}
			if !strings.Contains(out, tool) {
				t.Errorf("render.sh does not name the missing %s:\n%s", tool, out)
			}
			if vhsRan(t, st) {
				t.Errorf("render.sh invoked vhs without %s installed", tool)
			}
		})
	}
}

// manyFamilies returns a family list that starts with the font and continues
// past what a pipe can buffer: Linux pipes hold 64 KiB and macOS only 16 KiB,
// and the demo is rendered on both. The first SIGPIPE version of this script
// matched the font in a pipeline ending in `grep -q`: grep exited at the first
// match, upstream tr died of SIGPIPE, and pipefail turned exit 141 into
// "$FONT is not installed" — an untrue failure on any font-rich machine. A
// small list here would let that bug pass, so the list must overflow the
// largest pipe buffer the script can meet.
func manyFamilies(t *testing.T) []string {
	t.Helper()
	families := []string{"JetBrains Mono"}
	var b strings.Builder
	b.WriteString("JetBrains Mono\n")
	for i := 0; b.Len() <= 128<<10; i++ {
		family := fmt.Sprintf("A Font Family %d", i)
		families = append(families, family)
		b.WriteString(family)
		b.WriteByte('\n')
	}
	return families
}

// The success path: the font is listed (first, followed by more families than
// a pipe buffer holds) and every tool is present, so the script must build and
// hand off to vhs — exit 0, with the marker proving vhs actually ran.
func TestRenderScriptBuildsAndRunsVhsWhenEverythingIsPresent(t *testing.T) {
	st := prepareStubs(t, manyFamilies(t))
	out, err := runRenderScript(t, st)
	if err != nil {
		t.Fatalf("render.sh exited non-zero with the font and all tools present:\n%s", out)
	}
	if !vhsRan(t, st) {
		t.Errorf("render.sh exited 0 without invoking vhs; the success path must reach vhs:\n%s", out)
	}
	marker, err := os.ReadFile(st.marker)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(marker), "docs/demo/llm-data.tape") {
		t.Errorf("vhs was not run on the tape from the repository root:\n%s", marker)
	}
	makeCall, err := os.ReadFile(st.makeMarker)
	if err != nil {
		t.Fatalf("render.sh did not record its build step: %v", err)
	}
	if got, want := string(makeCall), "make build\n"; got != want {
		t.Errorf("build invocation = %q, want %q", got, want)
	}
}

// The README tells the operator to run the script, and Git only carries the
// executable bit if it is set on the index entry, so it is checked here: a
// render instruction that cannot be executed as written is docs drift. The
// script's own behavior — that a failed preflight is never survived — is
// what the stub-executable tests above prove, so this test does not grep the
// script's source for shell options: the same text in a comment or dead code
// would pass that, and a behavior-preserving refactor could fail it.
func TestRenderScriptIsExecutable(t *testing.T) {
	info, err := os.Stat(renderScript)
	if err != nil {
		t.Fatalf("cannot stat %s: %v", renderScript, err)
	}
	if info.Mode()&0o111 == 0 {
		t.Errorf("%s is not executable; the docs tell the reader to run it directly", renderScript)
	}
}
