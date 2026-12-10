#!/bin/sh
# Print the commit SHA that a git directory points at, or "unknown". Reads .git/HEAD, the ref and
# packed-refs directly, so it needs no git binary. Used by apps/api/Dockerfile when COMMIT is not set.
# Usage: sh scripts/git-sha.sh [git-dir]   (default: .git)
d="${1:-.git}"
sha=unknown
if head=$(cat "$d/HEAD" 2>/dev/null); then
  case "$head" in
    "ref: "*)
      ref="${head#ref: }"
      s=$(cat "$d/$ref" 2>/dev/null)
      [ -n "$s" ] || s=$(grep " $ref\$" "$d/packed-refs" 2>/dev/null | cut -d' ' -f1 | head -n 1)
      ;;
    *) s="$head" ;;
  esac
  if printf '%s' "$s" | grep -Eq '^[0-9a-f]{40}$'; then sha="$s"; fi
fi
printf '%s\n' "$sha"
