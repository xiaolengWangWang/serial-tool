#!/usr/bin/env bash
# Called only after required build/test jobs and artifact checks have passed.
set -euo pipefail
tag=$1
sha=$2
title=$3
notes=$4
assets=$5
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
[[ "$sha" =~ ^[0-9a-f]{40}$ ]]
test -s "$notes"
test -s "$assets/SHA256SUMS.txt"
(cd "$assets" && sha256sum -c SHA256SUMS.txt)
# A tag must never be moved. Resolve annotated tags to the commit.
git fetch --no-tags origin "refs/tags/$tag:refs/tags/$tag" 2>/dev/null || true
if git show-ref --verify --quiet "refs/tags/$tag"; then
  test "$(git rev-parse "refs/tags/$tag^{commit}")" = "$sha"
else
  # gh creates the tag when creating the release, using the exact built SHA.
  test "$(git rev-parse HEAD)" = "$sha"
fi
if existing=$(gh release view "$tag" --json isDraft,tagName,targetCommitish,assets); then
  jq -e --arg tag "$tag" '.tagName == $tag' <<< "$existing"
  # Published assets are immutable even if the tag still points at the same SHA.
  # Only an unpublished draft may be retried. Use a new version for repairs.
  if ! jq -e '.isDraft == true' <<< "$existing" >/dev/null; then
    echo "Release $tag is already published; refusing to replace its assets" >&2
    exit 1
  fi
  git fetch --no-tags origin "refs/tags/$tag:refs/tags/$tag"
  test "$(git rev-parse "$tag^{commit}")" = "$sha"
  while IFS= read -r name; do
    [[ "$name" != */* && -f "$assets/$name" ]] || { echo "Unexpected release asset: $name"; exit 1; }
  done < <(jq -r '.assets[].name' <<< "$existing")
  gh release upload "$tag" "$assets"/* --clobber
  gh release edit "$tag" --title "$title" --notes-file "$notes"
else
  test "$(git rev-parse HEAD)" = "$sha"
  gh release create "$tag" --target "$sha" --draft --title "$title" --notes-file "$notes" "$assets"/*
fi
gh release edit "$tag" --draft=false --latest
