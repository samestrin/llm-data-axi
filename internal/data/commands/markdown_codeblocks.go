package commands

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

// MarkdownCodeblock is one fenced code block: its 1-based number among the
// blocks listed (after any --language filter), the language named on its
// fence ("(no language)" when the fence names none) and its code without
// the fence lines and trailing newlines.
type MarkdownCodeblock struct {
	Number   int    `json:"number"`
	Language string `json:"language"`
	Code     string `json:"code"`
}

// MarkdownCodeblocksResult is what markdown codeblocks prints. Blocks is
// never omitted: a file with none says blocks: [] and total: 0.
type MarkdownCodeblocksResult struct {
	Blocks []MarkdownCodeblock `json:"blocks"`
	Total  int                 `json:"total"`
}

// MarkdownCodeblockEntry is one listed block: its number and language, not
// its code.
type MarkdownCodeblockEntry struct {
	Number   int    `json:"number"`
	Language string `json:"language"`
}

// MarkdownCodeblocksList is what --list prints. It is a separate type so
// the code key is absent, not empty: a caller cannot mistake a dropped key
// for a block with no code.
type MarkdownCodeblocksList struct {
	Blocks []MarkdownCodeblockEntry `json:"blocks"`
	Total  int                      `json:"total"`
}

// markdownCodeblockRe is the llm-tools scan (llm-tools main 7802edf,
// internal/support/commands/markdown.go runMdCodeblocks), with one
// deliberate difference recorded in the changelog: the opening fence must
// start a line within CommonMark's three leading spaces, so a backtick
// fence indented inside a block is not a block, as the command help and the
// changelog state — llm-tools' unanchored scan counted such a fence. A
// block still opens on ``` plus a bare-word language and a newline, and
// closes at the next ```, lazily, as llm-tools' scan did. The shared
// scanMarkdown scanner is deliberately NOT used here, because it reads ~~~
// fences and unclosed fences as code, which this contract does not.
var markdownCodeblockRe = regexp.MustCompile("(?s)(?m)^ {0,3}```(\\w*)\n(.*?)```")

// newMarkdownCodeblocksCmd creates the markdown codeblocks subcommand.
func newMarkdownCodeblocksCmd() *cobra.Command {
	var language string
	var list bool
	cmd := &cobra.Command{
		Use:   "codeblocks FILE",
		Short: "List the fenced code blocks of a markdown file",
		Long: `List the fenced code blocks in a markdown file, in order, with each
block's number, the language named on its fence ("(no language)" when the
fence names none) and its code.

The scan is the one llm-tools used, so the blocks are the ones llm-tools
found: only a ` + "```" + ` fence opens a block, its info string must be a bare word
(go, not c++ or go title=x) followed by a newline, and the block ends at the
first closing ` + "```" + `. A ~~~ fence, an indented fence or an unclosed fence is
not a block. The scan does not track nesting: an unrecognized opener can leave
its closing fence to open a later block.

--language keeps only the blocks whose fence names that language (matched
case-insensitively) and renumbers what it keeps. --list drops the code and
keeps each block's number and language.

Output fields (TOON and --json):
  blocks   each block's number, language and code
  total    how many blocks are listed

Examples:
  llm-data markdown codeblocks README.md
  llm-data markdown codeblocks README.md --language go
  llm-data markdown codeblocks README.md --list --plain`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("language") && language == "" {
				return invalidFlagValue("language", language, "a language name, e.g. go")
			}
			content, err := readMarkdownFile(args[0])
			if err != nil {
				return err
			}
			// The scan expects "\n" after the fence's language, so a CRLF
			// file would match no fence and report total: 0. Reading it as
			// LF also keeps "\r" out of each block's code. A leading byte
			// order mark would keep a fence on line 1 from starting the line,
			// so it is dropped as scanMarkdown drops it.
			content = strings.ReplaceAll(strings.TrimPrefix(content, "\ufeff"), "\r\n", "\n")
			result := MarkdownCodeblocksResult{Blocks: []MarkdownCodeblock{}}
			for _, m := range markdownCodeblockRe.FindAllStringSubmatch(content, -1) {
				if language != "" && !strings.EqualFold(m[1], language) {
					continue
				}
				lang := m[1]
				if lang == "" {
					lang = "(no language)"
				}
				result.Blocks = append(result.Blocks, MarkdownCodeblock{
					Number:   len(result.Blocks) + 1,
					Language: lang,
					Code:     strings.TrimRight(m[2], "\n"),
				})
			}
			result.Total = len(result.Blocks)
			if list {
				l := MarkdownCodeblocksList{Blocks: make([]MarkdownCodeblockEntry, len(result.Blocks)), Total: result.Total}
				for i, b := range result.Blocks {
					l.Blocks[i] = MarkdownCodeblockEntry{Number: b.Number, Language: b.Language}
				}
				return output.New(GlobalJSONOutput, GlobalMinOutput, cmd.OutOrStdout()).Print(l, printMarkdownCodeblocksList)
			}
			return output.New(GlobalJSONOutput, GlobalMinOutput, cmd.OutOrStdout()).Print(result, printMarkdownCodeblocks)
		},
	}
	cmd.Flags().StringVar(&language, "language", "", "Only blocks whose fence names this language (case-insensitive)")
	cmd.Flags().BoolVar(&list, "list", false, "Only each block's number and language, not its code")
	return cmd
}

// printMarkdownCodeblocks prints the blocks as llm-tools did (the framed
// text), with the total the repo states so an empty file says TOTAL: 0
// instead of printing nothing.
func printMarkdownCodeblocks(w io.Writer, data interface{}) {
	r := data.(MarkdownCodeblocksResult)
	for _, b := range r.Blocks {
		fmt.Fprintln(w, strings.Repeat("=", 60))
		fmt.Fprintf(w, "CODE BLOCK %d: %s\n", b.Number, b.Language)
		fmt.Fprintln(w, strings.Repeat("=", 60))
		fmt.Fprintln(w, b.Code)
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "TOTAL: %d\n", r.Total)
}

func printMarkdownCodeblocksList(w io.Writer, data interface{}) {
	l := data.(MarkdownCodeblocksList)
	for _, b := range l.Blocks {
		fmt.Fprintf(w, "Block %d: %s\n", b.Number, b.Language)
	}
	fmt.Fprintf(w, "TOTAL: %d\n", l.Total)
}
