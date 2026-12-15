package commands

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

var (
	countMode      countModeValue
	countPath      string
	countRecursive bool
	countPattern   string
	countStyle     string
	countJSON      bool
	countMinimal   bool
	// Legacy flag aliases for backwards compatibility
	countCheckboxes bool
	countLines      bool
	countFiles      bool
)

// CountCheckboxResult holds checkbox count results
type CountCheckboxResult struct {
	Count     int     `json:"count"`
	Checked   int     `json:"checked"`
	Unchecked int     `json:"unchecked"`
	Partial   int     `json:"partial"`
	Percent   float64 `json:"percent"`
	// Skipped counts the FIFOs, devices and sockets a walk passed over:
	// reading one blocked or never ended.
	Skipped int `json:"skipped,omitempty"`
	// Help carries the next steps when the count is zero, nil otherwise.
	Help []string `json:"help,omitempty"`
}

// CountLinesResult holds line count results. Skipped is as in
// CountCheckboxResult.
type CountLinesResult struct {
	Count   int `json:"count"`
	Skipped int `json:"skipped,omitempty"`
	// Help carries the next steps when the count is zero, nil otherwise.
	Help []string `json:"help,omitempty"`
}

// CountFilesResult holds file count results
type CountFilesResult struct {
	Count int `json:"count"`
	// Help carries the next steps when the count is zero, nil otherwise.
	Help []string `json:"help,omitempty"`
}

// newCountCmd creates the count command
func newCountCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "count",
		Short: "Count checkboxes, lines, or files",
		Long: `Count checkboxes, lines, or files in a path.

Modes (use --mode or legacy flags):
  --mode checkboxes  or  --checkboxes  - Count [ ], [/], and [x] checkboxes in markdown files
  --mode lines       or  --lines       - Count lines in files
  --mode files       or  --files       - Count files matching pattern

One mode per run: naming the same mode twice is fine, two different modes
are a usage error. --pattern is read in files mode only and --style in
checkboxes mode only; either one passed in another mode is a usage error.

In a directory, every mode respects .gitignore patterns and skips .git and
dotfiles; --no-gitignore also counts ignored, hidden and .git files. An
unreadable .gitignore is exit 1.

Output fields (TOON and --json):
  count      the total
  checked, unchecked, partial, percent   checkboxes mode only
  skipped    FIFOs, devices and sockets passed over, when there were any
  help       next steps when the count is zero

Examples:
  llm-data count --mode checkboxes --path PLAN.md
  llm-data count --mode lines --path src -r
  llm-data count --mode files --path src --pattern "*.go" -r`,
		Args: noPositionalArgs("Pass the file or directory to count as --path <path>"),
		RunE: runCount,
	}
	countMode = countModeValue{}
	cmd.Flags().StringVar(&countPath, "path", "", "Path to count in (required)")
	cmd.Flags().Var(&countMode, "mode", "Count mode: checkboxes, lines, files")
	cmd.Flags().BoolVarP(&countRecursive, "recursive", "r", false, "Recursive search")
	cmd.Flags().StringVar(&countPattern, "pattern", "", "Glob pattern for files mode")
	cmd.Flags().StringVar(&countStyle, "style", "all", "Checkbox style: all, list, heading, table")
	// Legacy flags for backwards compatibility with Python version
	cmd.Flags().BoolVar(&countCheckboxes, "checkboxes", false, "Count checkboxes (legacy, use --mode checkboxes)")
	cmd.Flags().BoolVar(&countLines, "lines", false, "Count lines (legacy, use --mode lines)")
	cmd.Flags().BoolVar(&countFiles, "files", false, "Count files (legacy, use --mode files)")
	// Output format flags
	cmd.Flags().BoolVar(&countJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&countMinimal, "min", false, "Minimal --json or --plain output (no effect on TOON)")
	cmd.MarkFlagRequired("path")
	return cmd
}

func runCount(cmd *cobra.Command, args []string) error {
	target, err := filepath.Abs(countPath)
	if err != nil {
		return fmt.Errorf("invalid path: %s", countPath)
	}

	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("path does not exist: %s", target)
	}
	if err := requireRegularFile(target); err != nil {
		return err
	}

	mode, err := countSelectedMode()
	if err != nil {
		return err
	}
	switch countStyle {
	case "", "all", "list", "heading", "table":
	default:
		return invalidFlagValue("style", countStyle, "all, list, heading or table")
	}
	if cmd.Flags().Changed("pattern") && mode != "files" {
		return &usageHelpError{
			err:  &output.UsageError{Msg: fmt.Sprintf("--pattern applies to files mode only, not %s: it would be ignored", mode)},
			help: []string{"Drop --pattern, or pass --mode files to count the files it matches"},
		}
	}
	if cmd.Flags().Changed("style") && mode != "checkboxes" {
		return &usageHelpError{
			err:  &output.UsageError{Msg: fmt.Sprintf("--style applies to checkboxes mode only, not %s: it would be ignored", mode)},
			help: []string{"Drop --style, or pass --mode checkboxes to count that style of checkbox"},
		}
	}

	noGitignore, _ := cmd.Flags().GetBool("no-gitignore")
	rule, err := newWalkRule(target, info.IsDir(), noGitignore)
	if err != nil {
		return err
	}
	warnIgnoredRoot(cmd, rule.ignorer, target)

	switch mode {
	case "checkboxes":
		return runCountCheckboxes(cmd, rule, target, info)
	case "lines":
		return runCountLines(cmd, rule, target, info)
	default: // "files"; the mode was validated above
		return runCountFiles(cmd, rule, target, info)
	}
}

// countModeValue is --mode. It keeps every value given, where StringVar
// keeps only the last: `--mode lines --mode files` counted files and dropped
// lines without a word.
type countModeValue []string

func (v *countModeValue) String() string {
	if len(*v) == 0 {
		return ""
	}
	return (*v)[len(*v)-1]
}

func (v *countModeValue) Set(s string) error {
	*v = append(*v, s)
	return nil
}

func (v *countModeValue) Type() string { return "string" }

// countSelectedMode is the one mode --mode and the legacy --checkboxes,
// --lines and --files select between them. The same mode named twice is one
// mode; two different modes are a usage error naming the flags that chose
// them, since count runs one and used to drop the rest silently.
func countSelectedMode() (string, error) {
	var flags, modes []string
	pick := func(flag, mode string) {
		flags = append(flags, flag)
		for _, m := range modes {
			if m == mode {
				return
			}
		}
		modes = append(modes, mode)
	}
	for _, m := range countMode {
		switch m {
		case "checkboxes", "lines", "files":
		default:
			return "", invalidFlagValue("mode", m, "checkboxes, lines or files")
		}
		pick("--mode "+m, m)
	}
	for _, legacy := range []struct {
		set  bool
		mode string
	}{{countCheckboxes, "checkboxes"}, {countLines, "lines"}, {countFiles, "files"}} {
		if legacy.set {
			pick("--"+legacy.mode, legacy.mode)
		}
	}

	switch len(modes) {
	case 0:
		return "", &usageHelpError{
			err:  &output.UsageError{Msg: "missing --mode: pass --mode checkboxes, lines or files (or --checkboxes, --lines, --files)"},
			help: []string{"Pass --mode checkboxes, lines or files"},
		}
	case 1:
		return modes[0], nil
	}
	return "", &usageHelpError{
		err:  &output.UsageError{Msg: fmt.Sprintf("conflicting modes: %s select %s; count runs one mode at a time", strings.Join(flags, ", "), strings.Join(modes, " and "))},
		help: []string{"Pass one --mode: checkboxes, lines or files"},
	}
}

// noPositionalArgs refuses a positional argument for a command that reads
// its input from flags. cobra.NoArgs says only `unknown command "stray"`;
// this names the word and, in help, the flag that takes it. Before it,
// `highest stray` described the working directory and `count stray --lines`
// counted as if the word were not there, both exiting 0.
func noPositionalArgs(help string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		return &usageHelpError{
			err:  &output.UsageError{Msg: fmt.Sprintf("%s takes no positional arguments, got %q", cmd.Name(), strings.Join(args, " "))},
			help: []string{help},
		}
	}
}

func runCountCheckboxes(cmd *cobra.Command, rule *walkRule, target string, info os.FileInfo) error {
	var filesToCheck []string

	if info.IsDir() {
		if !countRecursive {
			matches, _ := filepath.Glob(filepath.Join(target, "*.md"))
			var err error
			if filesToCheck, err = keptByRule(rule, matches); err != nil {
				return err
			}
		} else {
			filesToCheck = []string{}
			err := filepath.Walk(target, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return nil
				}
				if rule.skipDir(path, info) {
					return filepath.SkipDir
				}
				if info.IsDir() {
					return rule.enterDir(path)
				}
				if strings.HasSuffix(path, ".md") && !rule.skipFile(path, info) {
					filesToCheck = append(filesToCheck, path)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	} else {
		filesToCheck = []string{target}
	}
	filesToCheck, skipped := dropSpecialFiles(filesToCheck)

	checked := 0
	unchecked := 0
	partial := 0

	// Regex patterns for checkboxes
	listCheckedRe := regexp.MustCompile(`- \[[xX]\]`)
	listUncheckedRe := regexp.MustCompile(`- \[ \]`)
	listPartialRe := regexp.MustCompile(`- \[/\]`)
	headingCheckedRe := regexp.MustCompile(`(?m)^#{1,6}\s+.*\[[xX]\]`)
	headingUncheckedRe := regexp.MustCompile(`(?m)^#{1,6}\s+.*\[ \]`)
	headingPartialRe := regexp.MustCompile(`(?m)^#{1,6}\s+.*\[/\]`)
	tableCheckedRe := regexp.MustCompile(`\|\s*\[[xX]\]\s*\|`)
	tableUncheckedRe := regexp.MustCompile(`\|\s*\[ \]\s*\|`)
	tablePartialRe := regexp.MustCompile(`\|\s*\[/\]\s*\|`)

	for _, filePath := range filesToCheck {
		content, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}

		contentStr := stripFencedCodeBlocks(string(content))

		style := countStyle
		if style == "" {
			style = "all"
		}

		if style == "all" || style == "list" {
			checked += len(listCheckedRe.FindAllString(contentStr, -1))
			unchecked += len(listUncheckedRe.FindAllString(contentStr, -1))
			partial += len(listPartialRe.FindAllString(contentStr, -1))
		}

		if style == "all" || style == "heading" {
			checked += len(headingCheckedRe.FindAllString(contentStr, -1))
			unchecked += len(headingUncheckedRe.FindAllString(contentStr, -1))
			partial += len(headingPartialRe.FindAllString(contentStr, -1))
		}

		if style == "all" || style == "table" {
			checked += len(tableCheckedRe.FindAllString(contentStr, -1))
			unchecked += len(tableUncheckedRe.FindAllString(contentStr, -1))
			partial += len(tablePartialRe.FindAllString(contentStr, -1))
		}
	}

	total := checked + unchecked + partial
	percent := 0.0
	if total > 0 {
		percent = float64(checked) / float64(total) * 100
	}

	result := CountCheckboxResult{
		Count:     total,
		Checked:   checked,
		Unchecked: unchecked,
		Partial:   partial,
		Percent:   percent,
		Skipped:   skipped,
		Help:      emptyHelp(total == 0, countCheckboxZeroHelp(info.IsDir())...),
	}

	formatter := output.New(countJSON, countMinimal, cmd.OutOrStdout())
	return formatter.Print(result, func(w io.Writer, data interface{}) {
		r := data.(CountCheckboxResult)
		fmt.Fprintf(w, "COUNT: %d\n", r.Count)
		fmt.Fprintf(w, "CHECKED: %d\n", r.Checked)
		fmt.Fprintf(w, "UNCHECKED: %d\n", r.Unchecked)
		fmt.Fprintf(w, "PARTIAL: %d\n", r.Partial)
		fmt.Fprintf(w, "PERCENT: %.0f%%\n", r.Percent)
		if r.Skipped > 0 {
			fmt.Fprintf(w, "SKIPPED: %d (not a regular file)\n", r.Skipped)
		}
	})
}

// countCheckboxZeroHelp is the next step a checkbox count of zero offers.
// It leaves out a flag the caller already passed, as grepZeroMatchHelp does:
// telling an agent to add -r when it did is advice it cannot act on. The
// last step is unconditional, so an empty result always has something to say.
func countCheckboxZeroHelp(isDir bool) []string {
	var help []string
	if isDir && !countRecursive {
		help = append(help, "Add -r to count checkboxes in subdirectories too")
	}
	if countStyle != "" && countStyle != "all" {
		help = append(help, "Add --style all to count list, heading and table checkboxes")
	}
	// '[[]' matches a literal '[' without a backslash: TOON escapes
	// backslashes inside quoted strings, so a `\[` hint would read
	// differently in --axi than in --json.
	return append(help, "Run `llm-data grep '[[]' <path>` to see the checkbox lines in a file")
}

// countLinesZeroHelp is the next step a line count of zero offers: the
// files are empty or the walk missed them.
func countLinesZeroHelp(isDir bool) []string {
	var help []string
	if isDir && !countRecursive {
		help = append(help, "Add -r to count lines in subdirectories too")
	}
	return append(help, "Run `llm-data catfiles <path>` to check the files have content")
}

// countFilesZeroHelp is the next step a file count of zero offers, given the
// effective pattern ("*" when the caller passed none). A pattern containing
// ** already walks recursively, so -r would add nothing there.
func countFilesZeroHelp(pattern string) []string {
	var help []string
	if pattern != "*" {
		help = append(help, "Drop --pattern to count every file")
	}
	if !countRecursive && !strings.Contains(pattern, "**") {
		help = append(help, "Add -r to count files in subdirectories too")
	}
	return append(help, "Run `llm-data tree --path <dir>` to see what the directory holds")
}

// keptByRule returns the paths of a listing that rule does not leave out. A
// path that cannot be stat'ed stays, as dropSpecialFiles keeps it. A listing
// can reach below the root, so the .gitignore of each directory down to a
// path's own is read first, as a walk would.
func keptByRule(rule *walkRule, paths []string) ([]string, error) {
	var kept []string
	for _, p := range paths {
		if err := rule.enterDirsTo(p); err != nil {
			return nil, err
		}
		if info, err := os.Lstat(p); err == nil && rule.skipFile(p, info) {
			continue
		}
		kept = append(kept, p)
	}
	return kept, nil
}

// dropSpecialFiles removes the FIFOs, devices and sockets from files and
// returns how many it removed. A file that cannot be stat'ed stays, as before.
func dropSpecialFiles(files []string) ([]string, int) {
	kept := files[:0]
	skipped := 0
	for _, f := range files {
		if info, err := os.Lstat(f); err == nil && isSpecialFile(f, info) {
			skipped++
			continue
		}
		kept = append(kept, f)
	}
	return kept, skipped
}

// stripFencedCodeBlocks removes content inside fenced code blocks (``` or ~~~)
// so that checkboxes inside code examples are not counted.
func stripFencedCodeBlocks(content string) string {
	lines := strings.Split(content, "\n")
	var result []string
	inFence := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if !inFence {
			result = append(result, line)
		}
	}

	return strings.Join(result, "\n")
}

func runCountLines(cmd *cobra.Command, rule *walkRule, target string, info os.FileInfo) error {
	var filesToCheck []string

	if info.IsDir() {
		if countRecursive {
			err := filepath.Walk(target, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return nil
				}
				if rule.skipDir(path, info) {
					return filepath.SkipDir
				}
				if info.IsDir() {
					return rule.enterDir(path)
				}
				if !rule.skipFile(path, info) {
					filesToCheck = append(filesToCheck, path)
				}
				return nil
			})
			if err != nil {
				return err
			}
		} else {
			entries, _ := os.ReadDir(target)
			var names []string
			for _, e := range entries {
				if !e.IsDir() {
					names = append(names, filepath.Join(target, e.Name()))
				}
			}
			var err error
			if filesToCheck, err = keptByRule(rule, names); err != nil {
				return err
			}
		}
	} else {
		filesToCheck = []string{target}
	}
	filesToCheck, skipped := dropSpecialFiles(filesToCheck)

	totalLines := 0
	for _, filePath := range filesToCheck {
		content, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}
		lines := strings.Count(string(content), "\n")
		// If file doesn't end with newline but has content, count as 1 line
		if len(content) > 0 && content[len(content)-1] != '\n' {
			lines++
		}
		totalLines += lines
	}

	result := CountLinesResult{
		Count:   totalLines,
		Skipped: skipped,
		Help:    emptyHelp(totalLines == 0, countLinesZeroHelp(info.IsDir())...),
	}
	formatter := output.New(countJSON, countMinimal, cmd.OutOrStdout())
	return formatter.Print(result, func(w io.Writer, data interface{}) {
		r := data.(CountLinesResult)
		fmt.Fprintf(w, "COUNT: %d\n", r.Count)
		if r.Skipped > 0 {
			fmt.Fprintf(w, "SKIPPED: %d (not a regular file)\n", r.Skipped)
		}
	})
}

func runCountFiles(cmd *cobra.Command, rule *walkRule, target string, info os.FileInfo) error {
	if !info.IsDir() {
		result := CountFilesResult{Count: 1}
		formatter := output.New(countJSON, countMinimal, cmd.OutOrStdout())
		return formatter.Print(result, func(w io.Writer, data interface{}) {
			r := data.(CountFilesResult)
			fmt.Fprintf(w, "COUNT: %d\n", r.Count)
		})
	}

	pattern := countPattern
	if pattern == "" {
		pattern = "*"
	}

	count := 0
	if countRecursive || strings.Contains(pattern, "**") {
		err := filepath.Walk(target, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if rule.skipDir(path, info) {
				return filepath.SkipDir
			}
			if info.IsDir() {
				return rule.enterDir(path)
			}
			if !rule.skipFile(path, info) {
				if pattern == "*" || pattern == "**/*" {
					count++
				} else {
					matched, _ := filepath.Match(filepath.Base(pattern), filepath.Base(path))
					if matched {
						count++
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		_ = pattern // silence unused variable warning in cases where we don't use it
	} else {
		matches, _ := filepath.Glob(filepath.Join(target, pattern))
		kept, err := keptByRule(rule, matches)
		if err != nil {
			return err
		}
		for _, m := range kept {
			info, err := os.Stat(m)
			if err == nil && !info.IsDir() {
				count++
			}
		}
	}

	result := CountFilesResult{
		Count: count,
		Help:  emptyHelp(count == 0, countFilesZeroHelp(pattern)...),
	}
	formatter := output.New(countJSON, countMinimal, cmd.OutOrStdout())
	return formatter.Print(result, func(w io.Writer, data interface{}) {
		r := data.(CountFilesResult)
		fmt.Fprintf(w, "COUNT: %d\n", r.Count)
	})
}
