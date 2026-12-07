#!/bin/sh
set -eu

if [ "$(uname -s)" != "Darwin" ]; then
	echo "make install is only supported on macOS" >&2
	exit 1
fi

src_app="${1:-dist/Prompts.app}"
install_dir="${2:-/Applications}"
identity="${3:-auto}"
launch="${4:-1}"

if [ "$identity" = "auto" ]; then
	found=$(security find-identity -v -p codesigning 2>/dev/null | awk '
		/"Developer ID Application:/ { print $2; found = 1; exit }
		/"Apple Development:/ && !dev { dev = $2 }
		END { if (!found && dev) print dev }
	' || true)
	if [ -n "$found" ]; then
		identity="$found"
	else
		identity="-"
	fi
fi

if [ ! -d "$src_app" ]; then
	echo "install.sh: source bundle not found: $src_app" >&2
	exit 1
fi

mkdir -p "$install_dir"
install_dir=$(cd -- "$install_dir" && pwd -P)
target="$install_dir/Prompts.app"
target_exe="$target/Contents/MacOS/prompts"

stage=$(mktemp -d "$install_dir/.Prompts.app.install.XXXXXX")
had_prev=0
swapped=0

cleanup() {
	if [ "$had_prev" -eq 1 ] && [ "$swapped" -eq 0 ]; then
		if [ -e "$stage/Prompts.app.prev" ] || [ -L "$stage/Prompts.app.prev" ]; then
			if [ ! -e "$target" ] && [ ! -L "$target" ]; then
				mv "$stage/Prompts.app.prev" "$target" || true
			fi
		fi
	fi
	rm -rf "$stage"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

ditto "$src_app" "$stage/Prompts.app"
codesign --force --deep --sign "$identity" "$stage/Prompts.app"
codesign --verify --deep --strict "$stage/Prompts.app"

find_pids() {
	ps -axo pid=,comm= | TARGET_EXE="$target_exe" awk '
	BEGIN { exe = ENVIRON["TARGET_EXE"] }
	{
		pid = $1
		sub(/^[[:space:]]*[0-9]+[[:space:]]+/, "")
		if ($0 == exe) print pid
	}'
}

pids=$(find_pids)
if [ -n "$pids" ]; then
	for pid in $pids; do
		kill "$pid" 2>/dev/null || true
	done
	i=0
	while [ "$i" -lt 30 ]; do
		if [ -z "$(find_pids)" ]; then
			break
		fi
		sleep 0.1
		i=$((i + 1))
	done
	remaining=$(find_pids)
	if [ -n "$remaining" ]; then
		for pid in $remaining; do
			kill -9 "$pid" 2>/dev/null || true
		done
		sleep 0.2
	fi
fi

if [ -e "$target" ] || [ -L "$target" ]; then
	mv "$target" "$stage/Prompts.app.prev"
	had_prev=1
fi
mv "$stage/Prompts.app" "$target"
swapped=1

if [ "$launch" = "1" ]; then
	open -a "$target"
fi

echo "Installed $target (codesign: $identity)"
