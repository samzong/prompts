import os
import re
import sys
from pathlib import Path


tag = sys.argv[1]
pattern = r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$"
if not re.fullmatch(pattern, tag):
    sys.exit(f"Invalid SemVer release tag: {tag}")

version = tag[1:]
file_version = Path("VERSION").read_text().strip()
if file_version != version:
    sys.exit(f"VERSION {file_version!r} does not match tag version {version!r}")

main_go = Path("main.go").read_text()
match = re.search(r'var version = "([^"]+)"', main_go)
if not match or match.group(1) != version:
    sys.exit(f"main.go version does not match tag version {version!r}")

is_prerelease = "-" in version
metadata = (
    f"version={version}\n"
    f"is_prerelease={str(is_prerelease).lower()}\n"
    f"make_latest={str(not is_prerelease).lower()}\n"
)
print(metadata, end="")
if output := os.environ.get("GITHUB_OUTPUT"):
    with open(output, "a") as handle:
        handle.write(metadata)
