package commands

import (
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/samestrin/llm-data-axi/v2/internal/data/gitignore"
	"github.com/samestrin/llm-data-axi/v2/internal/data/utils"
	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

var (
	multigrepPath        string
	multigrepKeywords    string
	multigrepExtensions  string
	multigrepIgnoreCase  bool
	multigrepMaxPerKw    int
	multigrepNoExclude   bool
	multigrepJSON        bool
	multigrepMinimal     bool
	multigrepDefinitions bool
	multigrepOutputDir   string
	multigrepFull        bool
)

type matchInfo struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	Content    string `json:"content"`
	Truncated  bool   `json:"truncated,omitempty"`
	FullLength int    `json:"full_length,omitempty"`

	// whole is the trimmed line before any cut. Unexported, so it is never
	// encoded: it exists for --output-dir, whose files carry whole lines.
	whole string
}

// The count fields below carry no omitempty on purpose (AXI principles 4
// and 5): a keyword with zero matches must print `match_count: 0`, not an
// absent field that reads the same as a failure. Truncated here means the
// per-keyword cap (--max-per-keyword); a cut Content line sets
// matchInfo.Truncated instead.
type keywordResult struct {
	MatchCount        int         `json:"match_count"`
	MC                *int        `json:"mc,omitempty"`
	FilesMatched      []string    `json:"files_matched,omitempty"`
	FM                []string    `json:"fm,omitempty"`
	DefinitionMatches []matchInfo `json:"definition_matches,omitempty"`
	DM                []matchInfo `json:"dm,omitempty"`
	OtherMatches      []matchInfo `json:"other_matches,omitempty"`
	OM                []matchInfo `json:"om,omitempty"`
	Truncated         bool        `json:"truncated,omitempty"`
	T                 *bool       `json:"t,omitempty"`
}

// MultigrepResult represents the overall multigrep result. Every count is a
// pointer so a set 0 is still printed (AXI principles 4 and 5) while --min,
// which sets only the short aliases, omits the long names instead of emitting
// a contradicting 0 beside them.
type MultigrepResult struct {
	KeywordsSearched    *int                      `json:"keywords_searched,omitempty"`
	KeywordsWithMatches *int                      `json:"keywords_with_matches,omitempty"`
	TotalMatches        *int                      `json:"total_matches,omitempty"`
	KS                  *int                      `json:"ks,omitempty"`
	KWM                 *int                      `json:"kwm,omitempty"`
	TM                  *int                      `json:"tm,omitempty"`
	SearchPath          string                    `json:"search_path,omitempty"`
	SP                  string                    `json:"sp,omitempty"`
	FilesSearched       *int                      `json:"files_searched,omitempty"`
	FS                  *int                      `json:"fs,omitempty"`
	Results             map[string]*keywordResult `json:"results,omitempty"`
	// NonRegularSkipped names each FIFO, device or socket the walk passed
	// over: reading a FIFO with no writer blocked the run forever.
	NonRegularSkipped []string `json:"non_regular_skipped,omitempty"`
	// OutputFiles maps each keyword to the file --output-dir wrote it to.
	OutputFiles map[string]string         `json:"output_files,omitempty"`
	R           map[string]*keywordResult `json:"r,omitempty"`
	Help        []string                  `json:"help,omitempty"`
}

// newMultigrepCmd creates the multigrep command
func newMultigrepCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "multigrep",
		Short: "Search for multiple keywords in parallel",
		Long: `Search for multiple keywords in parallel with intelligent output management.
Prioritizes definition matches (function, class, const declarations) over usage matches.

With --path naming a file, matches are labelled with that file's path. With
--output-dir each keyword is written to its own file, and output_files maps
each keyword to the file it was written to. A FIFO, device, directory or
symlink already at a keyword's file name fails the run (exit 1,
failed_writes) before any file is written.

Respects .gitignore patterns by default and skips .git and dotfiles;
--no-gitignore also searches ignored, hidden and .git files (default-excluded
directories such as node_modules still need --no-exclude). An unreadable
.gitignore is exit 1.

Examples:
  llm-data multigrep --path ./src --keywords "useState,useEffect" --extensions "ts,tsx"
  llm-data multigrep --path . --keywords "NewRootCmd" -d
  llm-data multigrep --path src --keywords "parse,render" --output-dir /tmp/kw`,
		RunE: runMultigrep,
	}

	cmd.Flags().StringVar(&multigrepPath, "path", "", "Path to search in (required)")
	cmd.Flags().StringVar(&multigrepKeywords, "keywords", "", "Comma-separated keywords to search (required)")
	cmd.Flags().StringVar(&multigrepExtensions, "extensions", "", "Filter by file extensions (e.g., 'ts,tsx,js')")
	cmd.Flags().BoolVarP(&multigrepIgnoreCase, "ignore-case", "i", false, "Case-insensitive search")
	cmd.Flags().IntVar(&multigrepMaxPerKw, "max-per-keyword", 10, "Max matches per keyword")
	cmd.Flags().BoolVar(&multigrepNoExclude, "no-exclude", false, "Don't exclude common directories")
	cmd.Flags().BoolVar(&multigrepJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&multigrepMinimal, "min", false, "Minimal --json or --plain output (no effect on TOON)")
	cmd.Flags().BoolVarP(&multigrepDefinitions, "definitions", "d", false, "Show only definition matches")
	cmd.Flags().StringVarP(&multigrepOutputDir, "output-dir", "o", "", "Write results to directory (one file per keyword)")
	cmd.Flags().BoolVar(&multigrepFull, "full", false, "Emit whole matching lines instead of truncating them at 80 bytes")

	cmd.MarkFlagRequired("path")
	cmd.MarkFlagRequired("keywords")

	return cmd
}

func runMultigrep(cmd *cobra.Command, args []string) error {
	keywords := parseKeywords(multigrepKeywords)
	if len(keywords) == 0 {
		return fmt.Errorf("no keywords provided")
	}

	path, err := filepath.Abs(multigrepPath)
	if err != nil {
		return fmt.Errorf("invalid path: %w", err)
	}

	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return fmt.Errorf("path does not exist: %s", path)
	}

	noGitignore, _ := cmd.Flags().GetBool("no-gitignore")
	rule, err := newWalkRule(path, info != nil && info.IsDir(), noGitignore)
	if err != nil {
		return err
	}
	warnIgnoredRoot(cmd, rule.ignorer, path)

	// Parse extensions
	var extensions []string
	if multigrepExtensions != "" {
		for _, ext := range strings.Split(multigrepExtensions, ",") {
			ext = strings.TrimSpace(ext)
			ext = strings.TrimPrefix(ext, ".")
			if ext != "" {
				extensions = append(extensions, ext)
			}
		}
	}

	// Collect files to search
	files, nonRegular, err := collectFiles(rule, path, extensions)
	if err != nil {
		return err
	}

	// Definition patterns
	defPatterns := []string{
		`^\s*(export\s+)?(const|let|var|function|class|interface|type|enum)\s+%s\b`,
		`^\s*(export\s+)?async\s+function\s+%s\b`,
		`^\s*(public|private|protected)?\s*(static\s+)?(async\s+)?%s\s*[(<]`,
		`^\s*def\s+%s\s*\(`,
		`^\s*class\s+%s\s*[:(]`,
		`^\s*func\s+%s\s*\(`,
		`^\s*func\s+\([^)]*\)\s+%s\s*\(`, // Go method
	}

	// Search in parallel
	results := make(map[string]*keywordResult)
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, kw := range keywords {
		wg.Add(1)
		go func(keyword string) {
			defer wg.Done()
			result := searchKeyword(path, showPaths(path).shown, files, keyword, defPatterns)
			mu.Lock()
			results[keyword] = result
			mu.Unlock()
		}(kw)
	}

	wg.Wait()

	// Calculate totals
	totalMatches := 0
	keywordsWithMatches := 0
	for _, r := range results {
		totalMatches += r.MatchCount
		if r.MatchCount > 0 {
			keywordsWithMatches++
		}
	}

	// Write output files if requested
	var outputFiles map[string]string
	if multigrepOutputDir != "" {
		if err := os.MkdirAll(multigrepOutputDir, 0755); err != nil {
			return fmt.Errorf("failed to create output directory: %w", err)
		}

		// A write that fails fails the run. It used to warn on stderr while
		// stdout reported the matches and the run exited 0, so a caller went
		// looking for files that were never written.
		var failed []pathFailure
		outputFiles = keywordFileNames(multigrepOutputDir, slices.Sorted(maps.Keys(results)))

		// Check every target before writing any. A FIFO at a keyword's file
		// name hung the run, and a symlink was written through, overwriting
		// the file it pointed at.
		for _, keyword := range slices.Sorted(maps.Keys(results)) {
			if keywordFile := outputFiles[keyword]; !isWritableTarget(keywordFile) {
				failed = append(failed, pathFailure{File: keywordFile, Reason: notRegularReason})
			}
		}
		if len(failed) > 0 {
			return failedKeywordWrites(fmt.Sprintf("refused %d of %d keyword files in %s, so wrote none", len(failed), len(results), multigrepOutputDir), failed)
		}

		for _, keyword := range slices.Sorted(maps.Keys(results)) {
			r := results[keyword]
			keywordFile := outputFiles[keyword]

			var lines []string
			for _, m := range r.DefinitionMatches {
				lines = append(lines, fmt.Sprintf("DEF: %s:%d: %s", m.File, m.Line, m.whole))
			}
			for _, m := range r.OtherMatches {
				lines = append(lines, fmt.Sprintf("USE: %s:%d: %s", m.File, m.Line, m.whole))
			}

			content := strings.Join(lines, "\n")
			if len(lines) > 0 {
				content += "\n"
			}
			if err := os.WriteFile(keywordFile, []byte(content), 0644); err != nil {
				failed = append(failed, pathFailure{File: keywordFile, Reason: failureReason(err)})
			}
		}
		if len(failed) > 0 {
			return failedKeywordWrites(fmt.Sprintf("failed to write %d of %d keyword files to %s", len(failed), len(results), multigrepOutputDir), failed)
		}
	}

	// Build result struct
	shownPath := showPaths(path).shown
	filesSearched := len(files)
	keywordsSearchedCount := len(keywords)
	var mgResult MultigrepResult
	if multigrepMinimal {
		mgResult = MultigrepResult{
			KS:  &keywordsSearchedCount,
			KWM: &keywordsWithMatches,
			TM:  &totalMatches,
			SP:  shownPath,
			FS:  &filesSearched,
			R:   results,
		}
	} else {
		mgResult = MultigrepResult{
			KeywordsSearched:    &keywordsSearchedCount,
			KeywordsWithMatches: &keywordsWithMatches,
			TotalMatches:        &totalMatches,
			SearchPath:          shownPath,
			FilesSearched:       &filesSearched,
			Results:             results,
		}
	}

	mgResult.OutputFiles = outputFiles
	shownAt := showPaths(path)
	for _, p := range nonRegular {
		mgResult.NonRegularSkipped = append(mgResult.NonRegularSkipped, shownAt.show(p))
	}

	if totalMatches == 0 {
		mgResult.Help = multigrepZeroMatchHelp()
	}
	if !multigrepFull && anyContentTruncated(results) {
		mgResult.Help = append(mgResult.Help, "Whole lines: rerun with --full")
	}

	formatter := output.New(multigrepJSON, multigrepMinimal, cmd.OutOrStdout())
	return formatter.Print(mgResult, func(w io.Writer, data interface{}) {
		fmt.Fprintln(w, strings.Repeat("=", 70))
		fmt.Fprintln(w, "MULTIGREP RESULTS")
		fmt.Fprintln(w, strings.Repeat("=", 70))
		fmt.Fprintf(w, "Search Path: %s\n", shownPath)
		fmt.Fprintf(w, "Files Searched: %d\n", len(files))
		for _, p := range mgResult.NonRegularSkipped {
			fmt.Fprintf(w, "Skipped (not a regular file): %s\n", p)
		}
		fmt.Fprintf(w, "Keywords: %d\n", len(keywords))
		fmt.Fprintf(w, "Total Matches: %d\n", totalMatches)
		fmt.Fprintln(w, strings.Repeat("=", 70))
		fmt.Fprintln(w)

		for _, kw := range keywords {
			r := results[kw]
			fmt.Fprintf(w, "KEYWORD: %s\n", kw)
			fmt.Fprintf(w, "  Matches: %d in %d files\n", r.MatchCount, len(r.FilesMatched))

			if len(r.DefinitionMatches) > 0 {
				fmt.Fprintln(w, "  DEFINITIONS:")
				for _, m := range r.DefinitionMatches {
					fmt.Fprintf(w, "    → %s:%d: %s\n", m.File, m.Line, m.Content)
				}
			}

			if !multigrepDefinitions && len(r.OtherMatches) > 0 {
				fmt.Fprintln(w, "  USAGES (sample):")
				for _, m := range r.OtherMatches {
					fmt.Fprintf(w, "    - %s:%d: %s\n", m.File, m.Line, m.Content)
				}
			}

			if contentTruncated(r, !multigrepDefinitions) {
				fmt.Fprintln(w, "  (long lines truncated; rerun with --full)")
			}

			if r.Truncated {
				fmt.Fprintln(w, "  (results truncated)")
			}
			fmt.Fprintln(w)
		}

		fmt.Fprintf(w, "KEYWORDS_SEARCHED: %d\n", len(keywords))
		fmt.Fprintf(w, "KEYWORDS_WITH_MATCHES: %d\n", keywordsWithMatches)
		fmt.Fprintf(w, "TOTAL_MATCHES: %d\n", totalMatches)
	})
}

// multigrepZeroMatchHelp is the next step a run with no match for any keyword
// offers, leaving out what the caller already did.
func multigrepZeroMatchHelp() []string {
	var help []string
	if !multigrepIgnoreCase {
		help = append(help, "Add -i to match case-insensitively")
	}
	if multigrepExtensions != "" {
		help = append(help, "Drop --extensions to search every file type")
	}
	if !multigrepNoExclude {
		help = append(help, "Add --no-exclude to also search node_modules and other default-excluded directories")
	}
	return append(help, "Run `llm-data grep <regex> <path>` to search by regular expression")
}

// keywordFileNames picks the --output-dir file for each keyword. A keyword
// that is already a safe file name keeps keyword_<keyword>.txt. Any other is
// made safe by replacing each unsafe character with "_" and then given a
// short hash of the keyword: "a b" and "a_b" both became keyword_a_b.txt, and
// the second write replaced the first. Names are compared case-insensitively,
// because "Foo" and "foo" are one file on a case-insensitive filesystem.
func keywordFileNames(dir string, keywords []string) map[string]string {
	unsafe := regexp.MustCompile(`[^\w\-]`)
	names := make(map[string]string, len(keywords))
	used := make(map[string]bool, len(keywords))
	for _, keyword := range keywords {
		if !unsafe.MatchString(keyword) && !used[strings.ToLower(keyword)] {
			used[strings.ToLower(keyword)] = true
			names[keyword] = filepath.Join(dir, "keyword_"+keyword+".txt")
		}
	}
	for _, keyword := range keywords {
		if _, ok := names[keyword]; ok {
			continue
		}
		sum := sha256.Sum256([]byte(keyword))
		names[keyword] = filepath.Join(dir, fmt.Sprintf("keyword_%s_%x.txt", unsafe.ReplaceAllString(keyword, "_"), sum[:4]))
	}
	return names
}

// failedKeywordWrites is the error for keyword files that were refused or
// failed to write: summary, then each file with its reason.
func failedKeywordWrites(summary string, failed []pathFailure) error {
	names := make([]string, len(failed))
	for i, f := range failed {
		names[i] = f.File + ": " + f.Reason
	}
	return &dataError{
		msg:    summary + ": " + strings.Join(names, "; "),
		fields: map[string]any{"failed_writes": failed},
	}
}

func parseKeywords(s string) []string {
	var keywords []string
	for _, kw := range strings.Split(s, ",") {
		kw = strings.TrimSpace(kw)
		if kw != "" {
			keywords = append(keywords, kw)
		}
	}
	return keywords
}

func collectFiles(rule *walkRule, basePath string, extensions []string) (files, nonRegular []string, err error) {
	binaryExts := map[string]bool{
		"exe": true, "dll": true, "so": true, "dylib": true, "bin": true,
		"pyc": true, "pyo": true, "class": true, "jar": true, "zip": true,
		"tar": true, "gz": true, "png": true, "jpg": true, "jpeg": true,
		"gif": true, "ico": true, "svg": true, "woff": true, "woff2": true,
	}

	err = filepath.Walk(basePath, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			if info != nil && info.IsDir() {
				if rule.skipDir(path, info) {
					return filepath.SkipDir
				}
				// .git is the .gitignore rule's to skip, not --no-exclude's:
				// --no-gitignore searches it, as it does in grep.
				if !multigrepNoExclude && info.Name() != ".git" && utils.IsExcludedDir(info.Name()) {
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

		ext := strings.TrimPrefix(filepath.Ext(path), ".")

		// Skip binary files
		if binaryExts[strings.ToLower(ext)] {
			return nil
		}

		// Filter by extension if specified
		if len(extensions) > 0 {
			found := false
			for _, e := range extensions {
				if strings.EqualFold(ext, e) {
					found = true
					break
				}
			}
			if !found {
				return nil
			}
		}

		if isSpecialFile(path, info) {
			nonRegular = append(nonRegular, path)
			return nil
		}

		files = append(files, path)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return files, nonRegular, nil
}

// walkRule is the rule grep and catfiles apply to a directory walk, for the
// commands that share it: unless --no-gitignore is given, a .git below the
// root is not entered, and dotfiles and the files the repository's .gitignore
// files ignore are left out. A file named outright is never filtered.
type walkRule struct {
	root    string
	ignorer *gitignore.Parser
}

// newWalkRule reads the rule for a walk of root. A .gitignore that cannot be
// read is an error, not an empty one: going on would search everything it was
// there to leave out.
func newWalkRule(root string, isDir, noGitignore bool) (*walkRule, error) {
	if noGitignore || !isDir {
		return &walkRule{root: root}, nil
	}
	ignorer, err := gitignore.NewParser(root)
	if err != nil {
		return nil, err
	}
	return &walkRule{root: root, ignorer: ignorer}, nil
}

// warnIgnoredRoot keeps the ignore rule on an explicitly named root, but makes
// the resulting empty success visible outside the command's structured result.
func warnIgnoredRoot(cmd *cobra.Command, ignorer *gitignore.Parser, root string) {
	if ignorer != nil && ignorer.IsIgnored(root) {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: path %q is git-ignored; use --no-gitignore to include it\n", showPaths(root).shown)
	}
}

// skipDir reports whether a walk passes over directory path entirely.
func (r *walkRule) skipDir(path string, info os.FileInfo) bool {
	return skipGitDir(r.root, path, info, r.ignorer != nil)
}

// enterDir reads the .gitignore of directory path as a walk enters it. One
// that cannot be read is an error, as at the root.
func (r *walkRule) enterDir(path string) error {
	if r.ignorer == nil {
		return nil
	}
	return r.ignorer.EnterDir(path)
}

// enterDirsTo reads the .gitignore of each directory from the root down to
// the one holding path, for a listing that reaches below the root without a
// walk.
func (r *walkRule) enterDirsTo(path string) error {
	if r.ignorer == nil {
		return nil
	}
	rel, err := filepath.Rel(r.root, filepath.Dir(path))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	dir := r.root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		if err := r.ignorer.EnterDir(dir); err != nil {
			return err
		}
	}
	return nil
}

// skipFile reports whether a walk leaves out file path.
func (r *walkRule) skipFile(path string, info os.FileInfo) bool {
	if r.ignorer == nil {
		return false
	}
	return strings.HasPrefix(info.Name(), ".") || r.ignorer.IsIgnored(path)
}

// searchKeyword labels each match with its file's path relative to basePath.
// When basePath is itself the file, that relative path is ".", which names no
// file; the match is labelled fileLabel, the file as the run prints it.
func searchKeyword(basePath, fileLabel string, files []string, keyword string, defPatterns []string) *keywordResult {
	result := &keywordResult{
		FilesMatched:      []string{},
		DefinitionMatches: []matchInfo{},
		OtherMatches:      []matchInfo{},
	}

	// Compile definition regexes
	var defRegexes []*regexp.Regexp
	for _, pattern := range defPatterns {
		re, err := regexp.Compile(fmt.Sprintf(pattern, regexp.QuoteMeta(keyword)))
		if err == nil {
			defRegexes = append(defRegexes, re)
		}
	}

	filesMatchedSet := make(map[string]bool)

	for _, filePath := range files {
		content, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}

		lines := strings.Split(string(content), "\n")
		for lineNum, line := range lines {
			var matches bool
			if multigrepIgnoreCase {
				matches = strings.Contains(strings.ToLower(line), strings.ToLower(keyword))
			} else {
				matches = strings.Contains(line, keyword)
			}

			if matches {
				result.MatchCount++
				relPath, _ := filepath.Rel(basePath, filePath)
				if relPath == "." {
					relPath = fileLabel
				}
				filesMatchedSet[relPath] = true

				// Check if it's a definition
				isDefinition := false
				for _, re := range defRegexes {
					if re.MatchString(line) {
						isDefinition = true
						break
					}
				}

				trimmed := strings.TrimSpace(line)
				info := matchInfo{
					File:    relPath,
					Line:    lineNum + 1,
					Content: trimmed,
					whole:   trimmed,
				}
				// Cut at collection, not at print time: the structured modes
				// marshal this struct directly, so a whole line stored here was
				// a whole line emitted in --json and --axi while plain mode cut
				// it at 80 -- two different contracts for one flag.
				if !multigrepFull && len(trimmed) > 80 {
					info.Content = truncate(trimmed, 80)
					info.Truncated = true
					info.FullLength = len(trimmed)
				}

				if isDefinition {
					if len(result.DefinitionMatches) < multigrepMaxPerKw {
						result.DefinitionMatches = append(result.DefinitionMatches, info)
					}
				} else {
					if len(result.OtherMatches) < multigrepMaxPerKw {
						result.OtherMatches = append(result.OtherMatches, info)
					}
				}

				if len(result.DefinitionMatches) >= multigrepMaxPerKw &&
					len(result.OtherMatches) >= multigrepMaxPerKw {
					result.Truncated = true
				}
			}
		}
	}

	for f := range filesMatchedSet {
		result.FilesMatched = append(result.FilesMatched, f)
	}
	// Sorted, because a map's order is random: the same search printed its
	// files in a different order on each run.
	sort.Strings(result.FilesMatched)

	return result
}

// anyContentTruncated reports whether any match's content line was cut,
// so the output can say so and offer --full (AXI principle 3). It feeds the
// structured help only, and --json and --axi emit OtherMatches even under -d,
// so a cut usage counts here whatever -d says.
func anyContentTruncated(results map[string]*keywordResult) bool {
	for _, r := range results {
		if contentTruncated(r, true) {
			return true
		}
	}
	return false
}

// contentTruncated reports whether one keyword's displayed matches had a line
// cut. withOther says whether OtherMatches are displayed: in -d/--definitions
// mode the plain printer hides them, so they must not raise its hint there,
// because a cut usage the caller cannot see is not a cut the caller can act
// on with --full.
func contentTruncated(r *keywordResult, withOther bool) bool {
	for _, m := range r.DefinitionMatches {
		if m.Truncated {
			return true
		}
	}
	if !withOther {
		return false
	}
	for _, m := range r.OtherMatches {
		if m.Truncated {
			return true
		}
	}
	return false
}

// truncate cuts s to at most maxLen bytes and marks the cut with "...". The
// cut backs off to a rune start, so a multi-byte rune straddling maxLen is
// dropped whole rather than split into invalid UTF-8.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return cutAtRuneStart(s, maxLen) + "..."
}

// cutAtRuneStart returns the longest prefix of s that is at most maxLen bytes
// and ends on a rune boundary. It is the shared cut behind truncate() and the
// git-context diff cut, so neither can split a multi-byte rune. Callers guard
// len(s) > maxLen before calling.
func cutAtRuneStart(s string, maxLen int) string {
	cut := maxLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
