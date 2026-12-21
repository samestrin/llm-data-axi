package mcpserver

import (
	"encoding/json"
)

// ToolPrefix is the prefix for all llm-data tools
const ToolPrefix = "llm_data_"

const relativePathBaseDescription = " Relative paths are resolved from the MCP server's working directory."

// ToolDefinition defines a tool for the MCP SDK
type ToolDefinition struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// GetToolDefinitions returns tool definitions for the official MCP SDK
func GetToolDefinitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        ToolPrefix + "tree",
			Description: "Display directory structure as a tree. Respects .gitignore. Use max_entries to limit output." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string"
							},
							"depth": {
								"type": "integer",
								"description": "Maximum depth to display"
							},
							"max_entries": {
								"type": "integer",
								"description": "Maximum entries to display (default: 500, 0 = unlimited)"
							},
							"sizes": {
								"type": "boolean"
							},
							"exclude": {
								"type": "array",
								"items": {
									"type": "string"
								},
								"description": "Regex patterns to exclude (e.g., [\"test\", \"fixtures\"])"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering"
							},
							"no_default_excludes": {
								"type": "boolean",
								"description": "Disable default excludes (node_modules, vendor, target, etc.)"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "grep",
			Description: "Search for regex pattern in files. Supports case-insensitive search and line numbers." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"pattern": {
								"type": "string"
							},
							"paths": {
								"type": "array",
								"items": {
									"type": "string"
								}
							},
							"ignore_case": {
								"type": "boolean"
							},
							"line_numbers": {
								"type": "boolean"
							},
							"files_only": {
								"type": "boolean"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering"
							}
						},
						"required": ["pattern", "paths"]
					}`),
		},
		{
			Name:        ToolPrefix + "multiexists",
			Description: "Check if multiple files or directories exist. Returns detailed status for each path." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"paths": {
								"type": "array",
								"items": {
									"type": "string"
								}
							},
							"verbose": {
								"type": "boolean"
							}
						},
						"required": ["paths"]
					}`),
		},
		{
			Name:        ToolPrefix + "template",
			Description: "Variable substitution in template files. Supports [[var]] or {{var}} syntax, default [[var]] (the CLI defaults to {{var}}). Each vars value is substituted literal: a value starting with @ is not read as a file." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"vars": {
								"type": "object",
								"description": "Variable names to values. Values are substituted literal; a leading @ is not read as a file."
							},
							"syntax": {
								"type": "string",
								"enum": ["brackets", "braces"],
								"description": "brackets ([[var]], the default here; the CLI defaults to {{var}}) or braces ({{var}})"
							}
						},
						"required": ["file"]
					}`),
		},
		{
			Name:        ToolPrefix + "discover_tests",
			Description: "Discover test patterns, runners, and infrastructure in a project." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering: also report ignored test files, test directories and markers"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "multigrep",
			Description: "Search multiple keywords in parallel. Prioritizes definitions over usages." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"keywords": {
								"type": "string"
							},
							"path": {
								"type": "string",
								"description": "Path to search (default: current directory)"
							},
							"extensions": {
								"type": "string",
								"description": "Comma-separated file extensions (e.g., 'ts,tsx,js')"
							},
							"max_per_keyword": {
								"type": "integer",
								"description": "Max matches per keyword (default: 20)"
							},
							"ignore_case": {
								"type": "boolean"
							},
							"definitions_only": {
								"type": "boolean",
								"description": "Only show definition matches"
							},
							"output_dir": {
								"type": "string",
								"description": "Write per-keyword results to directory"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering"
							}
						},
						"required": ["keywords"]
					}`),
		},
		{
			Name:        ToolPrefix + "detect",
			Description: "Detect project type and technology stack." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string",
								"description": "Project path to analyze"
							},
							"dirs": {
								"type": "string",
								"description": "Subdirs for per-component detection (e.g., backend,frontend)"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering: also detect from ignored marker files and test directories"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "count",
			Description: "Count checkboxes, lines, or files. For checkboxes: returns TOTAL, CHECKED, UNCHECKED, COMPLETION%." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"mode": {
								"type": "string",
								"enum": ["checkboxes", "lines", "files"],
								"description": "What to count"
							},
							"path": {
								"type": "string",
								"description": "File or directory to analyze"
							},
							"recursive": {
								"type": "boolean"
							},
							"pattern": {
								"type": "string",
								"description": "Glob pattern (for files mode)"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering"
							}
						},
						"required": ["mode", "path"]
					}`),
		},
		{
			Name:        ToolPrefix + "git_context",
			Description: "Gather git information for LLM context." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string"
							},
							"include_diff": {
								"type": "boolean",
								"description": "Include diff statistics"
							},
							"since": {
								"type": "string",
								"description": "Only include commits since this date"
							},
							"max_commits": {
								"type": "integer",
								"description": "Maximum commits to show (default: 10)"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "repo_root",
			Description: "Find git repository root for a path." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string"
							},
							"validate": {
								"type": "boolean"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "highest",
			Description: "Find highest numbered directory or file. Returns HIGHEST, NAME, FULL_PATH, NEXT, COUNT." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string",
								"description": "Directory to search in (default: current directory). Ignored when paths holds a directory: paths takes precedence and path is not sent"
							},
							"paths": {
								"type": "array",
								"items": {
									"type": "string"
								},
								"description": "Multiple dirs to search. Takes precedence over path: when it holds a directory, path is not sent"
							},
							"pattern": {
								"type": "string",
								"description": "Custom regex for version extraction"
							},
							"type": {
								"type": "string",
								"enum": ["dir", "file", "both"],
								"description": "Type to search: dir, file, both (default: both)"
							},
							"prefix": {
								"type": "string",
								"description": "Prefix filter (e.g., 01-)"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering: also rank ignored and hidden entries"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "git_changes",
			Description: "Count and list git working tree changes with optional path filtering." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string",
								"description": "Path prefix filter"
							},
							"include_untracked": {
								"type": "boolean",
								"description": "Include untracked files (default: true)"
							},
							"staged_only": {
								"type": "boolean",
								"description": "Only show staged changes"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "yaml_get",
			Description: "Retrieve a value from YAML config by dot-notation key." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"key": {
								"type": "string",
								"description": "Dot-notation key"
							},
							"default": {
								"type": "string",
								"description": "Default if missing"
							}
						},
						"required": ["file", "key"]
					}`),
		},
		{
			Name:        ToolPrefix + "yaml_set",
			Description: "Store a value in YAML config at dot-notation key." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"key": {
								"type": "string",
								"description": "Dot-notation key"
							},
							"value": {
								"type": "string"
							},
							"create": {
								"type": "boolean",
								"description": "Create file if it doesn't exist"
							},
							"dry_run": {
								"type": "boolean",
								"description": "Preview only"
							},
							"quiet": {
								"type": "boolean",
								"description": "Suppress success messages"
							}
						},
						"required": ["file", "key", "value"]
					}`),
		},
		{
			Name:        ToolPrefix + "yaml_multiget",
			Description: "Retrieve multiple YAML values in a single call." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"keys": {
								"type": "array",
								"items": {
									"type": "string"
								},
								"description": "Keys (dot-notation)"
							},
							"defaults": {
								"type": "object",
								"description": "Defaults for keys"
							},
							"required_file": {
								"type": "string",
								"description": "File with required keys (one per line)"
							}
						},
						"required": ["file"]
					}`),
		},
		{
			Name:        ToolPrefix + "yaml_multiset",
			Description: "Set multiple YAML key-value pairs atomically." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"pairs": {
								"type": "object",
								"description": "Key-value pairs"
							},
							"create": {
								"type": "boolean",
								"description": "Create file if it doesn't exist"
							},
							"dry_run": {
								"type": "boolean",
								"description": "Preview only"
							},
							"quiet": {
								"type": "boolean",
								"description": "Suppress success messages"
							}
						},
						"required": ["file", "pairs"]
					}`),
		},
		{
			Name:        ToolPrefix + "markdown_headers",
			Description: "List the headers of a markdown file with their level and line. Lines inside fenced code blocks and a leading YAML frontmatter block are never headers." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"level": {
								"type": "string",
								"description": "Only these header levels, comma-separated (e.g. 1,2)"
							}
						},
						"required": ["file"]
					}`),
		},
		{
			Name:        ToolPrefix + "markdown_section",
			Description: "Extract one section of a markdown file by its header title (case-insensitive), up to the next header of the same or a higher level. A title that is not found is an error listing the file's headers." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"title": {
								"type": "string",
								"description": "Header title to extract"
							},
							"include_header": {
								"type": "boolean",
								"description": "Include the header line itself in the content"
							}
						},
						"required": ["file", "title"]
					}`),
		},
		{
			Name:        ToolPrefix + "markdown_frontmatter",
			Description: "Parse the leading YAML frontmatter block of a markdown file, keeping nested keys and lists. No block, an unterminated block and invalid YAML are each an error." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							}
						},
						"required": ["file"]
					}`),
		},
		{
			Name:        ToolPrefix + "markdown_tasks",
			Description: "List the task list items (- [ ], - [x]) of a markdown file with line, state and text, plus total, completed, incomplete and percent. Items inside fenced code blocks are not tasks." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"summary": {
								"type": "boolean",
								"description": "Only the counts, without the item list"
							}
						},
						"required": ["file"]
					}`),
		},
		{
			Name:        ToolPrefix + "markdown_codeblocks",
			Description: "List the fenced code blocks of a markdown file with their number, language and code, or only the numbers and languages with list. Only backtick fences whose info string is a bare word are blocks, as llm-tools scanned them; a tilde fence or an unclosed one is not a block." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"language": {
								"type": "string",
								"description": "Only blocks whose fence names this language (case-insensitive)"
							},
							"list": {
								"type": "boolean",
								"description": "Only each block's number and language, not its code"
							}
						},
						"required": ["file"]
					}`),
		},
		{
			Name:        ToolPrefix + "json_query",
			Description: "Retrieve a value from a JSON file by dot-notation path (users[0].name, users[-1], [0].name), with the path syntax of yaml_get. The file is always a file, never a JSON string; a path not in the file is an error." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"file": {
								"type": "string"
							},
							"path": {
								"type": "string",
								"description": "Dot-notation path to the value"
							}
						},
						"required": ["file", "path"]
					}`),
		},
		{
			Name:        ToolPrefix + "catfiles",
			Description: "Concatenate multiple files with path headers. Respects .gitignore." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"paths": {
								"type": "array",
								"items": {
									"type": "string"
								}
							},
							"max_size": {
								"type": "integer",
								"description": "Max size in MB (default: 10)"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering"
							}
						},
						"required": ["paths"]
					}`),
		},
		{
			Name:        ToolPrefix + "math",
			Description: "Evaluate mathematical expressions safely. Supports numbers, + - * / % ** (power), and abs, round, min, max, floor, ceil, sqrt, pow. Variables and other functions are not supported.",
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"expression": {
								"type": "string"
							}
						},
						"required": ["expression"]
					}`),
		},
		{
			Name:        ToolPrefix + "stats",
			Description: "Display directory statistics (file counts, size, extension breakdown)." + relativePathBaseDescription,
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"path": {
								"type": "string"
							},
							"no_gitignore": {
								"type": "boolean",
								"description": "Disable .gitignore filtering"
							}
						}
					}`),
		},
		{
			Name:        ToolPrefix + "runtime",
			Description: "Calculate elapsed time between epoch timestamps.",
			InputSchema: json.RawMessage(`{
						"type": "object",
						"properties": {
							"start": {
								"type": "integer",
								"description": "Start epoch timestamp (required)"
							},
							"end": {
								"type": "integer",
								"description": "End epoch timestamp (default: now)"
							},
							"format": {
								"type": "string",
								"enum": ["secs", "mins", "mins-secs", "hms", "human", "compact"],
								"description": "Output format (default: human)"
							},
							"precision": {
								"type": "integer",
								"description": "Decimal precision for output, 0 to 20 (default: 1)"
							},
							"label": {
								"type": "boolean",
								"description": "Include 'Runtime: ' prefix"
							},
							"raw": {
								"type": "boolean",
								"description": "Output raw number without unit suffix"
							}
						},
						"required": ["start"]
					}`),
		},
	}
}
