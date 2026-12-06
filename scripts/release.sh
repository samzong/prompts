#!/usr/bin/env bash
set -euo pipefail

NEW_VERSION="${1:-}"
if [[ -z "$NEW_VERSION" ]]; then
  echo "Usage: ./scripts/release.sh <version>" >&2
  exit 1
fi

if [[ -n "$(git status --porcelain)" ]]; then
  echo "Working tree is not clean." >&2
  exit 1
fi

printf '%s\n' "$NEW_VERSION" > VERSION
python3 - "$NEW_VERSION" <<'PY'
import re, sys
from pathlib import Path
ver = sys.argv[1]
p = Path("main.go")
text = p.read_text()
updated, count = re.subn(r'var version = "[^"]+"', f'var version = "{ver}"', text, count=1)
if count != 1:
    sys.exit("failed to update version in main.go")
p.write_text(updated)
PY

python3 scripts/check-release-tag.py "v$NEW_VERSION"
make test
git-cliff --tag "v$NEW_VERSION" --output CHANGELOG.md

git add VERSION main.go CHANGELOG.md
git commit -s -m "chore: bump version to $NEW_VERSION"
git tag -a "v$NEW_VERSION" -m "Release v$NEW_VERSION"
echo "Created tag v$NEW_VERSION. Push with: git push origin main --tags"
