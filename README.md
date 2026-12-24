# llm-data-axi

llm-data is a Go command-line tool, shipped with `llm-data-mcp`, an MCP adapter for it, that gives an AI agent, or you, commands to inspect and transform files, projects and configuration, with [AXI](https://axi.md)-compliant output built for agents to parse.

<a href="https://github.com/samestrin/llm-data-axi/actions/workflows/test.yml"><img src="https://github.com/samestrin/llm-data-axi/actions/workflows/test.yml/badge.svg" alt="CI"></a> <a href="https://github.com/samestrin/llm-data-axi/releases/latest"><img src="https://img.shields.io/github/v/release/samestrin/llm-data-axi" alt="Latest release"></a> <a href="LICENSE"><img src="https://img.shields.io/github/license/samestrin/llm-data-axi" alt="License"></a>

## Demo

<img src="docs/demo/llm-data.gif" alt="A terminal session running detect, grep and yaml get">

The under-30-second session runs against the release binary. The [VHS source and render instructions](docs/demo/README.md) are committed with the example project.

## Why

- **Inspect a project before acting.** Detect its stack, tests and Git state with deterministic commands.
- **Search without assembling shell pipelines.** Find one pattern or many keywords, read files and summarize directory contents through one interface.
- **Read and change structured data safely.** Address nested YAML keys, preview writes and substitute template variables without a model call.
- **Give an agent output it can parse.** Choose human-readable text, JSON or token-dense TOON, with consistent exit codes and no network calls.

## Install

### Release binaries

```bash
curl -fsSL https://raw.githubusercontent.com/samestrin/llm-data-axi/main/install.sh | sh
```

The installer places `llm-data` and `llm-data-mcp` in `~/.local/bin` without sudo. Add that directory to `PATH` if the installer reports that it is missing.

The release asset names are `llm-data-<os>-<arch>` and `llm-data-mcp-<os>-<arch>`, with `.exe` appended on Windows. Releases cover `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64` and `windows/amd64` on a best-effort basis.

For each selected platform, the installer downloads `SHA256SUMS.txt`, downloads both matching assets and verifies each SHA-256 checksum before installing either binary. A missing entry or mismatched checksum stops the installation.

Pin the latest release, `v2.2.0`, or choose another installed location:

```bash
curl -fsSL https://raw.githubusercontent.com/samestrin/llm-data-axi/main/install.sh | LLM_DATA_VERSION=v2.2.0 sh
curl -fsSL https://raw.githubusercontent.com/samestrin/llm-data-axi/main/install.sh | LLM_DATA_INSTALL_DIR="$HOME/bin" sh
```

### Go install

Go 1.24.0 or newer is required. These commands install into `GOBIN`, or into `GOPATH/bin` when `GOBIN` is unset:

```bash
go install github.com/samestrin/llm-data-axi/v2/cmd/llm-data@latest
go install github.com/samestrin/llm-data-axi/v2/cmd/llm-data-mcp@latest
```

### From source

```bash
git clone https://github.com/samestrin/llm-data-axi.git
cd llm-data-axi
git checkout v2.2.0
make build
make install
```

`make build` writes both binaries to `./build/`. `make install` copies them to `/usr/local/bin` and may require sudo.

### Agent integration

Run `setup` in a project to register llm-data with each agent named by `--target`, a comma-separated or repeated list of `claude`, `codex` and `opencode`. The default is `claude` alone:

| Target | What `setup` writes |
|---|---|
| `claude` | A SessionStart hook merged into `.claude/settings.json`, and the Agent Skill at `.claude/skills/llm-data/SKILL.md` |
| `codex` | A SessionStart hook merged into `.codex/hooks.json`, and `[features] hooks = true` in `.codex/config.toml` |
| `opencode` | A plugin at `.opencode/plugins/llm-data.js` that adds the home view to OpenCode's system context |

It preserves existing settings, writes only inside the project and leaves bytes unchanged on a second run. An unknown target is a usage error and nothing is written. The project path defaults to `.`:

```bash
llm-data setup
llm-data setup --dry-run
llm-data setup --target claude,codex,opencode
```

Install the same Agent Skill without the hook:

```bash
npx skills add samestrin/llm-data-axi --skill llm-data
```

Without a terminal (a script, CI, or an agent's shell), `npx skills add` cannot ask which agent to install for; name it and skip the prompt:

```bash
npx skills add samestrin/llm-data-axi --skill llm-data --agent claude-code -y
```

The skill says how to install the binary with `go install` or run it once with `go run` when it is not installed.

## Quick start

Run these commands in a Git project directory:

```bash
curl -fsSL https://raw.githubusercontent.com/samestrin/llm-data-axi/main/install.sh | LLM_DATA_VERSION=v2.2.0 sh
export PATH="$HOME/.local/bin:$PATH"
llm-data detect --path . --axi
llm-data git-changes --axi
```

In this repository, the `detect` command prints:

```text
framework: ""
has_tests: true
language: go
package_manager: go
pytest_available: false
stack: go
```

## Usage

| Command | What it does |
|---|---|
| `catfiles` | Concatenate multiple files with headers |
| `count` | Count checkboxes, lines, or files |
| `detect` | Detect project type and technology stack |
| `discover-tests` | Discover test patterns and infrastructure |
| `git-changes` | Count and list git working tree changes |
| `git-context` | Gather git repository context information |
| `grep` | Search for pattern in files |
| `highest` | Find highest numbered directory or file |
| `json` | Read a value from a JSON file by path (`json query`) |
| `markdown` | Read the headers, one section, the frontmatter, the tasks or the code blocks of a markdown file |
| `math` | Evaluate mathematical expressions safely |
| `multiexists` | Check if multiple files/directories exist |
| `multigrep` | Search for multiple keywords in parallel |
| `repo-root` | Find and output git repository root |
| `runtime` | Calculate and format elapsed time from epoch timestamps |
| `setup` | Register llm-data with Claude Code, Codex or OpenCode in this project |
| `stats` | Display directory statistics |
| `template` | Variable substitution in templates |
| `tree` | Display directory tree structure |
| `yaml` | Manage YAML configuration files |

Run `llm-data <command> --help` for every flag and default. These examples show the command shapes:

```bash
llm-data catfiles README.md docs/axi-audit.md --max-size 10 --axi
llm-data count --path . --mode files --recursive --axi
llm-data detect --path . --axi
llm-data discover-tests --path . --axi
llm-data git-changes --include-untracked --axi
llm-data git-context --max-commits 5 --include-diff --axi
llm-data grep "func New" internal/ -n --axi
llm-data highest --path docs --type file --axi
llm-data json query package.json version --axi
llm-data markdown headers README.md --level 2 --axi
llm-data markdown section README.md Configuration --include-header --axi
llm-data markdown frontmatter docs/page.md --axi
llm-data markdown tasks TODO.md --summary --axi
llm-data markdown codeblocks README.md --language go --axi
llm-data math "sqrt(16) + 2" --axi
llm-data multiexists README.md docs --verbose --no-fail --axi
llm-data multigrep --keywords "retry,backoff,timeout" --path . --axi
llm-data repo-root --path . --validate --axi
llm-data runtime --start 1760000000 --end 1760000065 --format human --axi
llm-data setup --path . --dry-run --axi
llm-data stats --path . --axi
llm-data template template.txt --var name=Ada --strict --axi
llm-data tree --path . --depth 3 --sizes --axi
```

`yaml` has four subcommands:

```bash
llm-data yaml get --file config.yaml server.port --axi
llm-data yaml set --file config.yaml server.port 8080 --dry-run --axi
llm-data yaml multiget --file config.yaml server.host server.port --axi
llm-data yaml multiset --file config.yaml server.port 8080 server.host localhost --dry-run --axi
```

## Configuration

| Name | Default | Meaning |
|---|---|---|
| `LLM_DATA_VERSION` | latest release | Release tag fetched by `install.sh`, such as `v2.2.0` |
| `LLM_DATA_INSTALL_DIR` | `$HOME/.local/bin` | Directory where `install.sh` places both binaries |
| `LLM_DATA_BASE_URL` | release selected by `LLM_DATA_VERSION` | Alternative release-asset base URL; takes precedence over `LLM_DATA_VERSION` |
| `LLM_DATA_BINARY` | automatic lookup | Explicit `llm-data` path for `llm-data-mcp`; otherwise lookup tries `PATH`, the server binary's directory and `/usr/local/bin/llm-data` |
| `LLM_DATA_MCP_AXI` | `true` | Requests TOON from the CLI; `false` selects `--json --min` |
| `LLM_DATA_MCP_DEBUG` | disabled | Set to `true` to log each MCP command line and timeout to stderr |

No API key or other secret is used. Two `template` options read data you name and put it in the output: `--var KEY=@PATH` reads any file the process can read, and `--env` makes every environment variable, secrets included, a template variable. Both are opt-in on the CLI. The MCP `template` tool offers neither: it passes `--literal-vars`, so a `vars` value starting with `@` is substituted as given and no file is read.

## Output and exit codes

| Flag | Output |
|---|---|
| none | Token-dense TOON, the default |
| `--axi` | TOON, the same as no flag (accepted alias); cannot be combined with `--json`, and `--axi=false` is rejected (usage error, exit 2) |
| `--json` | JSON |
| `--plain` | Human-readable text; cannot be combined with `--json` or `--axi` (usage error, exit 2) |
| `--min` | Shorter `--json` or `--plain` output; no effect on TOON |
| `--absolute` | Absolute paths in `tree`, `stats`, `multigrep`, `grep`, `catfiles`, `highest` and `git-context`; by default they print paths relative to the working directory, and a path outside it stays absolute. Other commands reject the flag; `repo-root` always prints an absolute root |

A bare `llm-data` prints the executable path, a description and the current repository context instead of a help page. Use `llm-data --help` for command help.

| Exit code | Meaning |
|---:|---|
| 0 | The command completed, including a valid empty result |
| 1 | The command failed; the error identifies the failure |
| 2 | Usage error, such as an unknown flag, invalid value or missing required argument |

Errors are written to stdout in the selected output format: TOON by default, JSON with `--json`, and `Error: ...` with `--plain`. A caller reads one stream whatever the format; stderr carries diagnostics only.

`llm-data-mcp` exposes the commands over MCP stdio as 26 tools: every command except `setup`, with `yaml` as four tools (`yaml_get`, `yaml_set`, `yaml_multiget`, `yaml_multiset`), `markdown` as five (`markdown_headers`, `markdown_section`, `markdown_frontmatter`, `markdown_tasks`, `markdown_codeblocks`) and `json` as one (`json_query`). Start it with `llm-data-mcp`; it invokes the CLI rather than reimplementing command behavior. A tool call can request `"format": "axi"` or `"format": "json"` to override the server default for that call, except on `runtime`, where `format` selects the elapsed-time format. A command that exits non-zero comes back as an error result (`isError: true`) carrying the CLI's own error output. The `template` tool defaults to `[[var]]` placeholders, where the CLI defaults to `{{var}}`; pass `"syntax": "braces"` for the CLI's form.

## Performance

These are the committed measurements for `llm-data 2.2.0`, measured on the release candidate before the tag and copied from the [generated performance table](benchmarks/results-performance.md). The raw timings are in [results-performance.json](benchmarks/results-performance.json), and [benchmarks/main.go](benchmarks/main.go) contains the measurement and report generator.

- **Date:** 2026-12-24
- **Machine:** Intel(R) Xeon(R) W-2295 CPU @ 3.00GHz, 36 threads, 141.2 GiB RAM, Debian GNU/Linux 13 (trixie), kernel 7.0.0-38-generic
- **Method:** 3 warmup runs, then 20 timed runs per case. Each timing is the wall-clock time of one `llm-data` process, from start to exit; runs are sequential.

| Case | Command | Input | Runs | Min (ms) | Median (ms) | Mean (ms) | Max (ms) |
|---|---|---|---:|---:|---:|---:|---:|
| cold start | `llm-data --version` | none | 20 | 1.81 | 1.94 | 1.97 | 2.32 |
| typical command | `llm-data detect --path .` | this repository | 20 | 2.44 | 2.54 | 2.58 | 2.92 |
| large input | `llm-data stats --path .` | 3,000 generated files | 20 | 22.81 | 23.41 | 23.44 | 24.31 |

Regenerate both result files with `go run ./benchmarks -perf`, or regenerate only the table from the committed raw timings with `go run ./benchmarks -perf -from-json`. These measurements do not compare another tool. The separate [token benchmark](benchmarks/RESULTS.md) compares TOON and JSON output sizes.

## How it works

The release contains two binaries. `llm-data` runs deterministic file, project, data and Git operations without calling a model or opening a network connection. `llm-data-mcp` is a stdio adapter that locates and invokes that CLI for environments that need MCP.

Most commands are read-only. The writers are `yaml set` and `yaml multiset` for the target YAML file, `setup` for project-local agent files, `template --output` for a rendered file and `multigrep --output-dir` for keyword result files. Those two write only to a new path or a regular file, and never through a symlink: a FIFO, device, directory or symlink at the target is refused and nothing is written.

The repository was extracted from [llm-tools](https://github.com/samestrin/llm-tools) so installing these data commands does not pull in unrelated storage and parsing dependencies.

## Limits

- There is no session-end lifecycle-capture hook, because `llm-data` keeps no session state (no transcript, no record of files touched) and has nothing of its own to capture; the session-start half ships for Claude Code, Codex and OpenCode.
- `help[]` next steps are scoped, not universal: the home view, an empty grep or multigrep, a truncated search line, a `catfiles` run cut at `--max-size`, `git-changes` outside a repository, every exit-2 error, `multiexists` with any missing path, and an empty or cut result from `count`, `highest`, `tree`, `stats`, `discover-tests` and `detect` carry them; other commands do not.
- `json query` prints an integer above 2^53 in TOON as a quoted string holding every digit, such as `value: "12345678901234567890"`: go-axi cannot emit it bare without losing digits. `--json` and `--plain` print it as a bare number with every digit.
- `math` returns an exact integer when every operand is an integer and the operator is `+`, `-`, `*`, `%`, a `/` that divides evenly or a `**` with a non-negative exponent: those compute with arbitrary-precision integers, so `2**53+1` is `9007199254740993` and `9223372036854775807+1` no longer wraps. Everything else is float64: a float operand, a `/` that does not divide evenly (`7/2` is `3.5`) or a negative exponent (`2**-1` is `0.5`). A number float64 cannot hold exactly is never printed as if it were: a float64 result above 2^53 in magnitude, an integer operand outside [-2^53, 2^53] that would flow into float64 arithmetic or a helper (`abs`, `round`, `sqrt` and the rest) and an exact `**` result over 32768 bits are refused with exit 1 naming the expression and the limit. Near that boundary, a `+` or `-` above 2^51 is checked against the exact rational answer and refused if the nearest float64 cannot represent it exactly; a large decimal literal that float64 cannot represent exactly is refused before evaluation for the same reason. `math` evaluates only numbers, those operators and its eight helpers: a comparison, a `?:` conditional, a boolean, a string, a name or any other function such as `int()` is refused with exit 1 naming the construct, because it would bypass the exact-integer check. Like `json query`, an exact integer above 2^53 prints in TOON as a quoted string holding every digit, such as `result: "9007199254740993"`; `--json` and `--plain` print it as a bare number with every digit.
- `yaml get` and `yaml multiget` report a scalar the way the file spells it. A plain scalar that is a valid JSON number keeps its spelling as a number (`1.0` stays `1.0`, `1e3` stays `1e3`), a YAML number JSON cannot represent (`0x1F`, `0777`) comes back as the string of its spelling, quoted scalars stay strings, and `true`, `false` and `null` keep their types; nothing is converted, so nothing is marked.
- `yaml set` and `yaml multiset` refuse a map-based write whose detached aliases would expand beyond 100,000 maps and sequences. Shared aliases must be copied before mutation so the write cannot change the anchor or another alias; the budget prevents a small alias chain from expanding exponentially, and a refused write leaves the file unchanged.
- As with `json query`, a YAML value whose digit string is above 2^53 prints in TOON as a quoted string holding every digit, such as `value: "12345678901234567890"`: go-axi cannot emit it bare without losing digits. `--json` and `--plain` print it as a bare number with every digit.
- The release platform matrix is best effort. Another OS or architecture requires a source build.
- `grep`, `multigrep`, `catfiles`, `tree`, `stats`, `count`, `discover-tests`, `detect` and `highest` follow one `.gitignore` rule. They read the repository's `.gitignore` files from the root down to the searched path, and each one below it as they enter its directory: the root is the nearest directory at or above the searched path holding a `.git` entry (a directory or a file; with none, the searched path is the root), a deeper `.gitignore` overrides a shallower one and a `!` negation re-includes. A directory the rules ignore is not entered, so its `.gitignore` is not read. They skip `.git`, and they do not read `.git/info/exclude` or the global excludes file (`core.excludesFile`). A `.gitignore` they read that exists but cannot be read is exit 1 naming the file, never an empty rule; `--no-gitignore` turns the rule off and searches `.git` too; `tree` also leaves out `.git` as a default exclude, so it needs `--no-default-excludes` as well. `discover-tests` and `detect` look up marker files and test directories by name, so they also hide one a `.gitignore` ignores but keep a dotfile marker such as `.mocharc.js`; `highest` never ranks an entry the rule leaves out, dotfiles included. When a root path named by the caller is itself ignored, the command still applies the rule and prints a warning on stderr naming `--no-gitignore`, so an empty result does not hide why the named path was skipped.
- Search and directory commands apply their documented size, entry or line limits unless a flag changes that behavior. Large generated or binary trees may need narrower paths or explicit filter flags.
- `setup --uninstall` removes only what `setup` wrote: its SessionStart hooks, the Agent Skill and the OpenCode plugin while their content is still `setup`'s, and a directory only when this run removed something from it and left it empty. An already empty directory, another tool's hooks, an edited skill, a plugin `setup` did not write and a non-empty directory are kept and reported as skipped with the reason. Codex's `[features] hooks = true` in `.codex/config.toml` is always kept and reported as skipped, because `setup` cannot tell whether it was its own; remove it by hand when no other hook needs it. A config without that enabled key is reported as unchanged; malformed TOML is an inspection error and uninstall writes nothing.
- `extract-relevant` and `extract-links` live in [llm-extract-axi](https://github.com/samestrin/llm-extract-axi), not in this binary. The commands here remain deterministic and do not call an LLM.
- `plan-type`, `project-components`, `tier-classifier` and `diff-smell` moved to cadence in v2.0.0. Use `cadence plan type`, `cadence plan components`, `cadence tier classify` and `cadence diff smell` instead; calling the old names here fails with an error naming the replacement.

The [AXI audit](docs/axi-audit.md) records the conformance evidence and remaining gaps.

## Documentation

- [AXI audit](docs/axi-audit.md)
- [AXI catalog entry](docs/axi-catalog-entry.yaml)
- [Demo source and rendering](docs/demo/README.md)
- [Release checklist](docs/release-checklist.md)
- [Agent Skill](skills/llm-data/SKILL.md)
- [Token benchmark](benchmarks/RESULTS.md)

## Development

```bash
make build
make test
make test-race
make lint
make test-cover
make hooks
```

CI runs formatting, `go vet` and the race-enabled tests, then fails below 80% total coverage. Repository contribution rules are in [AGENTS.md](AGENTS.md).

## Changelog

See [CHANGELOG.md](CHANGELOG.md) for released and unreleased changes.

## License

MIT; see [LICENSE](LICENSE).
