package commands

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samestrin/llm-data-axi/v2/internal/data/gitignore"
	"github.com/samestrin/llm-data-axi/v2/internal/data/utils"
	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

var (
	statsNoGitignore bool
	statsPath        string
	statsJSON        bool
	statsMinimal     bool
)

// newStatsCmd creates the stats command
func newStatsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Display directory statistics",
		Long: `Display statistics about a directory including file counts,
total size, and breakdown by file extension.

Examples:
  llm-data stats
  llm-data stats --path src
  llm-data stats --path . --no-gitignore --json`,
		Args: cobra.NoArgs,
		RunE: runStats,
	}
	cmd.Flags().StringVar(&statsPath, "path", ".", "Directory path to analyze")
	cmd.Flags().BoolVar(&statsNoGitignore, "no-gitignore", false, "Disable .gitignore filtering")
	cmd.Flags().BoolVar(&statsJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&statsMinimal, "min", false, "Minimal --json or --plain output (no effect on TOON)")
	return cmd
}

// ExtensionInfo represents file extension statistics.
type ExtensionInfo struct {
	Extension string `json:"extension,omitempty"`
	Ext       string `json:"ext,omitempty"`
	Count     int    `json:"count,omitempty"`
	C         int    `json:"c,omitempty"`
	Size      string `json:"size,omitempty"`
	S         string `json:"s,omitempty"`
}

// StatsResult is the stats output. The counts and the extension list carry
// no omitempty: an empty directory states files 0 and an empty by_extension
// rather than leaving the caller to guess what a missing field means.
type StatsResult struct {
	Path        string          `json:"path"`
	Files       int             `json:"files"`
	Directories int             `json:"directories"`
	TotalSize   string          `json:"total_size"`
	Extensions  []ExtensionInfo `json:"by_extension"`
	Help        []string        `json:"help,omitempty"`
}

// statsMinResult is StatsResult under --min, with abbreviated keys. It states
// its zeros too.
type statsMinResult struct {
	P    string          `json:"p"`
	F    int             `json:"f"`
	D    int             `json:"d"`
	S    string          `json:"s"`
	Ext  []ExtensionInfo `json:"ext"`
	Help []string        `json:"help,omitempty"`
}

// statsEmptyHelp is the next step a count of nothing offers. It leaves out
// --no-gitignore when the caller already passed it, but always keeps one
// unconditional step so an empty result never has nothing to say.
func statsEmptyHelp() []string {
	var help []string
	if !statsNoGitignore {
		help = append(help, "Add --no-gitignore to include ignored and hidden files")
	}
	return append(help, "Run `llm-data stats --path <parent>` to check the parent directory")
}

func runStats(cmd *cobra.Command, args []string) error {
	path, err := filepath.Abs(statsPath)
	if err != nil {
		return fmt.Errorf("invalid path: %s", statsPath)
	}

	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("path does not exist: %s", path)
	}

	if !info.IsDir() {
		return fmt.Errorf("path is not a directory: %s", path)
	}

	var ignorer *gitignore.Parser
	if !statsNoGitignore {
		ignorer, err = gitignore.NewParser(path)
		if err != nil {
			return err
		}
		warnIgnoredRoot(cmd, ignorer, path)
	}

	var totalFiles int
	var totalDirs int
	var totalSize int64
	extCounts := make(map[string]int)
	extSizes := make(map[string]int64)

	err = filepath.Walk(path, func(filePath string, fileInfo os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		// Skip hidden files unless --no-gitignore
		if !statsNoGitignore && strings.HasPrefix(fileInfo.Name(), ".") {
			if fileInfo.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Check gitignore
		if ignorer != nil && ignorer.IsIgnored(filePath) {
			if fileInfo.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if fileInfo.IsDir() {
			// A nested .gitignore that cannot be read fails the run, as one
			// at the root does.
			if ignorer != nil {
				if err := ignorer.EnterDir(filePath); err != nil {
					return err
				}
			}
			if filePath != path {
				totalDirs++
			}
		} else {
			totalFiles++
			size := fileInfo.Size()
			totalSize += size

			ext := strings.ToLower(filepath.Ext(fileInfo.Name()))
			if ext == "" {
				ext = "(no extension)"
			}
			extCounts[ext]++
			extSizes[ext] += size
		}

		return nil
	})
	if err != nil {
		return err
	}

	// Build extension list sorted by count
	type extInfo struct {
		ext   string
		count int
		size  int64
	}
	var exts []extInfo
	for ext, count := range extCounts {
		exts = append(exts, extInfo{ext, count, extSizes[ext]})
	}
	sort.Slice(exts, func(i, j int) bool {
		if exts[i].count != exts[j].count {
			return exts[i].count > exts[j].count
		}
		return exts[i].ext < exts[j].ext
	})

	extensions := []ExtensionInfo{}
	for _, e := range exts {
		extensions = append(extensions, ExtensionInfo{Extension: e.ext, Count: e.count, Size: utils.FormatSize(e.size)})
	}

	result := StatsResult{
		Path:        showPaths(path).shown,
		Files:       totalFiles,
		Directories: totalDirs,
		TotalSize:   utils.FormatSize(totalSize),
		Extensions:  extensions,
		Help:        emptyHelp(totalFiles == 0 && totalDirs == 0, statsEmptyHelp()...),
	}

	var data interface{} = result
	if statsMinimal {
		minExts := make([]ExtensionInfo, len(exts))
		for i, e := range exts {
			minExts[i] = ExtensionInfo{Ext: e.ext, C: e.count, S: utils.FormatSize(e.size)}
		}
		data = statsMinResult{P: result.Path, F: totalFiles, D: totalDirs, S: result.TotalSize, Ext: minExts, Help: result.Help}
	}

	formatter := output.New(statsJSON, statsMinimal, cmd.OutOrStdout())
	// The text form is printed from the full result whatever --min said, as
	// it was before the two shapes were split.
	return formatter.Print(data, func(w io.Writer, _ interface{}) {
		fmt.Fprintf(w, "PATH: %s\n", result.Path)
		fmt.Fprintf(w, "FILES: %d\n", result.Files)
		fmt.Fprintf(w, "DIRECTORIES: %d\n", result.Directories)
		fmt.Fprintf(w, "TOTAL_SIZE: %s\n", result.TotalSize)
		fmt.Fprintln(w)

		if len(result.Extensions) > 0 {
			fmt.Fprintln(w, "BY_EXTENSION:")
			for _, e := range result.Extensions {
				fmt.Fprintf(w, "  %s: %d files (%s)\n", e.Extension, e.Count, e.Size)
			}
		}
	})
}
