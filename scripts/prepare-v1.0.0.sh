#!/usr/bin/env bash
# Prepare version resources only. This does not publish or claim the release has passed audit.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
version=1.0.0
[[ "$(git branch --show-current)" == "release/v$version" ]] || { echo "Switch to release/v$version first"; exit 1; }
[[ -z "$(git status --porcelain)" ]] || { echo "Working tree must be clean"; exit 1; }
command -v python3 >/dev/null
command -v go >/dev/null
python3 - "$version" <<'PY'
import pathlib, re, sys, json
version = sys.argv[1]
parts = list(map(int, version.split('.')))
p = pathlib.Path('core/modes.go')
s = p.read_text(encoding='utf-8')
s, n = re.subn(r'^const Version = "[^"]+"$', f'const Version = "{version}"', s, flags=re.M)
assert n == 1, 'Expected exactly one version constant'
p.write_text(s, encoding='utf-8')
for path in ('apps/windows/versioninfo.json', 'apps/linux/versioninfo.json'):
    p = pathlib.Path(path)
    v = json.loads(p.read_text(encoding='utf-8'))
    for key in ('FileVersion', 'ProductVersion'):
        v['FixedFileInfo'][key].update(dict(zip(('Major','Minor','Patch','Build'), parts+[0])))
        v['StringFileInfo'][key] = version
    p.write_text(json.dumps(v, ensure_ascii=False, indent=2)+'\n', encoding='utf-8')
PY
for dir in apps/windows apps/linux; do
  (cd "$dir" && go run github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.5.0 -64 -o rsrc_windows_amd64.syso versioninfo.json)
done
go test -count=1 -timeout=5m ./...
git diff --stat
echo "Version resources prepared. Review changes, complete source audit and release notes, and commit on this branch."
echo "Run Windows/Android CI with publish=false before merging. Do not publish before release gates pass."
