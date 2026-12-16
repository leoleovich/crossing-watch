#!/usr/bin/env bash
# Render a deterministic badge from Go's aggregate statement coverage.
set -euo pipefail

if [[ $# != 2 ]]; then
  echo 'usage: coverage-badge.sh COVER_PROFILE OUTPUT_SVG' >&2
  exit 2
fi

report=$(go tool cover -func="$1")
percent=$(awk '$1 == "total:" { print $NF }' <<< "$report")
if [[ ! "$percent" =~ ^([0-9]|[1-9][0-9]|100)\.[0-9]%$ ]]; then
  echo 'could not read aggregate Go statement coverage' >&2
  exit 1
fi
if [[ "$percent" == 100.* && "$percent" != 100.0% ]]; then
  echo 'coverage cannot exceed 100%' >&2
  exit 1
fi

level=${percent%%.*}
color='#b31d28'
if (( level >= 85 )); then
  color='#237335'
elif (( level >= 70 )); then
  color='#467527'
elif (( level >= 50 )); then
  color='#8a6700'
fi

cat > "$2" <<SVG
<svg xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Go coverage: ${percent}" width="118" height="20" viewBox="0 0 118 20">
  <title>Go coverage: ${percent}</title>
  <clipPath id="badge"><rect width="118" height="20" rx="3"/></clipPath>
  <g clip-path="url(#badge)">
    <path fill="#555" d="M0 0h74v20H0z"/>
    <path fill="${color}" d="M74 0h44v20H74z"/>
  </g>
  <g fill="#fff" text-anchor="middle" font-family="Verdana,DejaVu Sans,sans-serif" font-size="11">
    <text x="37" y="14">Go coverage</text>
    <text x="96" y="14">${percent}</text>
  </g>
</svg>
SVG
printf '%s\n' "$percent"
