#!/usr/bin/env bash
# Renders docs/demo/llm-data.gif from docs/demo/llm-data.tape.
#
# vhs silently falls back to a serif font when JetBrains Mono is not installed,
# and a demo GIF shipped that way once: the tape sets FontFamily "JetBrains
# Mono", but nothing checked the font was present before a render. This script
# refuses to render until fontconfig lists it, checks the tools vhs records
# through, builds the binary the tape puts on PATH, and runs vhs from the
# repository root. Run it from anywhere.
set -euo pipefail

readonly FONT="JetBrains Mono"

fail() {
	echo "render.sh: $1" >&2
	exit 1
}

# The tape, the build and the GIF all live relative to the repository root, not
# to the caller's working directory.
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

if ! command -v fc-list >/dev/null 2>&1; then
	fail "fc-list is not on PATH; install fontconfig so $FONT can be checked, then re-run docs/demo/render.sh"
fi

# fc-list prints one line per face, and a line can hold several families
# separated by commas, so split on commas before comparing. The comparison is
# exact: a variant such as "JetBrains Mono ExtraBold" is a different family, and
# matching it would pass the check while vhs still renders with different
# metrics. The whole family list is collected before any match is attempted:
# piping straight into `grep -q` lets grep exit at the first match, tr then
# dies of SIGPIPE, and under pipefail the script would report the font missing
# on a machine with more families than a pipe buffer holds. That is the exact
# lie this script exists to prevent, so nothing here may exit early.
families="$(fc-list : family | tr ',' '\n')"
if ! grep -qxF "$FONT" <<<"$families"; then
	fail "$FONT is not installed (fc-list does not list it); vhs would fall back to a serif font and record that. Install $FONT, then re-run docs/demo/render.sh"
fi

for tool in vhs ttyd ffmpeg; do
	if ! command -v "$tool" >/dev/null 2>&1; then
		fail "$tool is not on PATH; see docs/demo/README.md for how to install it"
	fi
done

make build
exec vhs docs/demo/llm-data.tape
