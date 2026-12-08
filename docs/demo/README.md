# Demo

`llm-data.gif` in this directory is a real terminal session, recorded from the VHS tape beside it, `llm-data.tape`. The GIF is a file in this repository: there is no hosted recording link to go stale or disappear.

The session shows three commands against the binary `make build` produces, run in `docs/demo/example`:

| Command | What it shows |
| --- | --- |
| `llm-data detect --path .` | the example project's stack and package manager as one TOON document |
| `llm-data grep start_server . --axi -n` | the definition as a `matches[]` table with file, line and text |
| `llm-data yaml get --file config.yaml server` | the `server` mapping from `config.yaml` |

## The example project

`docs/demo/example/` is a small Python project — `requirements.txt`, `app.py` and `config.yaml` — that exists only for this recording. It is committed, so every render runs against the same files, and the tape enters it before the first command.

The files are the same everywhere, and so is every row: `llm-data grep` prints paths relative to the working directory by default, so the `grep` row reads `app.py,8,...` no matter where the tape is rendered. The recording no longer depends on the checkout location (`--absolute` would restore the old full-path rows; the tape does not pass it).

## What the session runs

A hidden step in the tape puts `./build` first on `PATH`, so `llm-data` in the recording is the binary `make build` just wrote, not an installed copy. Build it from the tag of the release being recorded, so the session shows what that release does:

```bash
git checkout <release tag>
make build
```

## Render it

Run `docs/demo/render.sh` from the repository root. It requires `vhs`, which records through `ttyd` and `ffmpeg`:

```bash
# macOS
brew install vhs ttyd ffmpeg
# Debian/Ubuntu
sudo apt install ttyd ffmpeg && go install github.com/charmbracelet/vhs@latest
```

`render.sh` checks the tools are installed, refuses to render when `fc-list` does not list the JetBrains Mono font, builds the binary the tape uses with `make build`, and then runs `vhs docs/demo/llm-data.tape`. The font check is there because vhs falls back to a serif font with no error when JetBrains Mono is missing, and a GIF was shipped that way once; install the font instead of relying on the fallback, because it is wide enough to wrap the `yaml get` line. The render writes `docs/demo/llm-data.gif`. Commit it with the tape change. The session is under 30 seconds; if a change pushes it past that, trim a `Sleep`, not a command.

Re-render it when a command the demo shows, its output, or `docs/demo/example` changes. `docs/release-checklist.md` makes that part of each release.

`yaml get` takes no lock and writes nothing since v2.0.2, so the tape needs no clean-up step: a render leaves the checkout clean.

## Check it without vhs

`vhs` is not installed on the build hosts, and a recording cannot be diffed. `tests/demo/demo_test.go` reads the tape, replays every `Type` line of it in one bash session (hidden setup included) against `./build/llm-data`, and checks each command's output. It also fails when the tape stops writing `docs/demo/llm-data.gif`, when a `docs/demo/` file links a hosted recording, or when the tape's timings add up to 30 seconds or more.

```bash
make build
go test ./tests/demo -v
```

