"""Validate release notes and version references from the repository root."""
import re
from pathlib import Path

source = Path("core/modes.go").read_text(encoding="utf-8")
version = re.search(r'^const Version = "([0-9]+[.][0-9]+[.][0-9]+)"$', source, re.M)[1]
notes = Path(f"docs/releases/release-v{version}.md")
lines = notes.read_text(encoding="utf-8").splitlines()
if not lines or not lines[0].startswith(f"# CommBox v{version} — ") or not any(line.strip() for line in lines[1:]):
    raise SystemExit(f"Invalid release notes in {notes}")
for name, pattern in [
    ("README.md", 'CommBox v{version} '),
    ("resources/Info.plist", '<string>{version}</string>'),
    ("apps/windows/versioninfo.json", '"ProductVersion": "{version}"'),
    ("apps/linux/versioninfo.json", '"ProductVersion": "{version}"'),
]:
    if pattern.format(version=version) not in Path(name).read_text(encoding="utf-8"):
        raise SystemExit(f"Missing version {version} in {name}")
print(f"Release documentation OK for {version}")
