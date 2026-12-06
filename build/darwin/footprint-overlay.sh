#!/bin/sh
set -eu
dir=$1
src="$(go env GOROOT)/src/runtime/mem_darwin.go"
mkdir -p "$dir"
awk '
/^func sysUnusedOS\(v unsafe.Pointer, n uintptr\) \{$/ { print; inside = 1; next }
inside && /^}$/ {
	print "\tif p, err := mmap(v, n, _PROT_READ|_PROT_WRITE, _MAP_ANON|_MAP_FIXED|_MAP_PRIVATE, -1, 0); p == v && err == 0 {"
	print "\t\treturn"
	print "\t}"
	print "\tmadvise(v, n, _MADV_FREE_REUSABLE)"
	print; inside = 0; done = 1; next
}
inside { next }
{ print }
END { if (!done) exit 3 }
' "$src" > "$dir/mem_darwin.go" || {
	echo "footprint-overlay.sh: sysUnusedOS not found in $src" >&2
	exit 1
}
printf '{"Replace":{"%s":"%s"}}\n' "$src" "$(cd "$dir" && pwd)/mem_darwin.go" > "$dir/overlay.json"
echo "-overlay=$(cd "$dir" && pwd)/overlay.json"
