#!/usr/bin/env bash
set -euo pipefail
command -v jq >/dev/null
command -v sha256sum >/dev/null
root=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/assets"
printf 'package' > "$tmp/assets/example.zip"
(cd "$tmp/assets" && sha256sum example.zip > SHA256SUMS.txt)
printf 'notes\n' > "$tmp/notes"
export TEST_GH_LOG="$tmp/gh.log"
export TEST_SHA=0123456789012345678901234567890123456789
cat > "$tmp/bin/git" <<'MOCK'
#!/bin/bash
case "$1" in
 fetch|show-ref) exit 0 ;;
 rev-parse) echo "$TEST_SHA" ;;
 *) exit 2 ;;
esac
MOCK
cat > "$tmp/bin/gh" <<'MOCK'
#!/bin/bash
printf '%s\n' "$*" >> "$TEST_GH_LOG"
if [[ "$1 $2" == "release view" ]]; then
 printf '{"isDraft":false,"tagName":"v1.2.3","assets":[{"name":"example.zip"}]}\n'
 exit 0
fi
exit 99
MOCK
chmod +x "$tmp/bin/git" "$tmp/bin/gh"
if PATH="$tmp/bin:$PATH" bash "$root/publish-verified-release.sh" v1.2.3 "$TEST_SHA" "CommBox v1.2.3" "$tmp/notes" "$tmp/assets" >"$tmp/output" 2>&1; then
 echo "published release was accepted" >&2
 exit 1
fi
grep -Fq "Release v1.2.3 is already published; refusing to replace its assets" "$tmp/output"
grep -q '^release view ' "$TEST_GH_LOG"
if grep -Eq 'release (upload|edit|create)' "$TEST_GH_LOG"; then
 echo "published release was mutated" >&2
 exit 1
fi
echo "immutable published release test passed"
