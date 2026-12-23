#!/usr/bin/env bash
# Releases origin/develop as the given version. See docs/DEVELOPMENT.md.
#
# Everything is built and checked once, from the exact commit that main will
# get. Until all of it has passed, main, develop and the tags stay as they are.
# Run the same command again to continue after a failure.
set -euo pipefail

version="${1:-}"
[[ $# -eq 1 && "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "usage: scripts/release.sh MAJOR.MINOR.PATCH" >&2; exit 2; }
tag="v$version"
candidate="candidate/$tag"

say() { printf '\n==> %s\n' "$*"; }
fail() { printf 'error: %s\n' "$*" >&2; exit 1; }
# Prints the newest run of a workflow for a commit, once GitHub has created it.
find_run() {
  local id
  for _ in $(seq 1 12); do
    id="$(gh run list --workflow "$1" --commit "$2" --event push --limit 1 --json databaseId --jq '.[0].databaseId // empty')"
    if [[ -n "$id" ]]; then echo "$id"; return; fi
    sleep "${GOORU_RELEASE_POLL:-5}"
  done
  return 1
}
require_run() {
  gh run watch "$1" --exit-status --interval 10 >/dev/null || fail "$2: $(gh run view "$1" --json url --jq .url)"
}

cd "$(git rev-parse --show-toplevel)"
gh auth status >/dev/null 2>&1 || fail "log in with: gh auth login"
git fetch --quiet origin main develop
main="$(git rev-parse origin/main)"
develop="$(git rev-parse origin/develop)"
if git show-ref --verify --quiet refs/heads/develop && [[ -n "$(git rev-list -1 origin/develop..develop)" ]]; then
  fail "develop has commits that are not pushed"
fi
[[ -z "$(git ls-remote origin "refs/tags/$tag")" ]] || fail "$tag exists already"
current="$(git show "$develop:VERSION")"
[[ "$version" != "$current" && "$(printf '%s\n' "$current" "$version" | sort -V | tail -1)" == "$version" ]] || fail "$version is not newer than $current"

say "Waiting for the tests of develop (${develop:0:9})"
ci="$(find_run ci.yml "$develop")" || fail "CI never ran for develop"
require_run "$ci" "develop does not pass its tests. For a flaky test, rerun the failed jobs, then run this again"

# A candidate from an earlier attempt still fits if neither branch has moved.
release="$(git ls-remote origin "refs/heads/$candidate" | cut -f1)"
if [[ -n "$release" ]]; then
  git fetch --quiet origin "$release"
  if [[ "$(git rev-parse "$release^1" "$release^2^")" != "$main"$'\n'"$develop" ]]; then release=""; fi
fi
resumed="$release"

if [[ -z "$release" ]]; then
  say "Preparing $version"
  tree="$(mktemp -d)"
  trap 'git worktree remove --force "$tree" 2>/dev/null || true' EXIT
  git worktree add --quiet --detach "$tree" "$develop"
  printf '%s\n' "$version" > "$tree/VERSION"
  sed -i "0,/^## \[Unreleased\]\$/s//&\n\n## [$version]/" "$tree/CHANGELOG.md"
  (cd "$tree" && node scripts/release-notes.mjs) || fail "write the release notes under Unreleased in CHANGELOG.md first"
  git -C "$tree" commit --quiet -m "release: prepare version $version" -- VERSION CHANGELOG.md
  prepared="$(git -C "$tree" rev-parse HEAD)"

  # The release is develop with the stable build channel, merged into main.
  sed -i 's/^true$/false/' "$tree/nix/build-channel.nix"
  [[ "$(tail -1 "$tree/nix/build-channel.nix")" == false ]] || fail "could not set nix/build-channel.nix to false"
  git -C "$tree" add nix/build-channel.nix
  release_tree="$(git -C "$tree" write-tree)"
  # Anything else would drop changes that only main has, or ship untested ones.
  merged_tree="$(git merge-tree --write-tree "$main" "$prepared" | head -1)" || fail "main and develop conflict; merge main into develop first"
  if [[ -n "$(git diff --name-only "$merged_tree" "$release_tree" -- ':!nix/build-channel.nix')" ]]; then
    fail "main has changes that develop lacks; merge main into develop first"
  fi
  release="$(git commit-tree "$release_tree" -p "$main" -p "$prepared" -m "Release $tag")"
  git push --quiet --force origin "$release:refs/heads/$candidate"
fi

say "Building and checking all packages (${release:0:9})"
run="$(find_run release.yml "$release")" || fail "the Release workflow did not start"
if [[ -n "$resumed" && "$(gh run view "$run" --json conclusion --jq .conclusion)" =~ ^(failure|cancelled|timed_out)$ ]]; then
  gh run rerun "$run" --failed
  sleep "${GOORU_RELEASE_POLL:-5}"
fi
require_run "$run" "a package failed, and nothing was published. Fix develop, or run this again to retry"

say "Publishing $tag"
prepared="$(git rev-parse "$release^2")"
git fetch --quiet origin develop
next="$(git rev-parse origin/develop)"
if [[ "$next" == "$develop" ]]; then
  next="$prepared"
else
  # develop moved during the build. Its new commits are not in this release.
  merged_tree="$(git merge-tree --write-tree "$next" "$prepared" | head -1)" || fail "develop changed and conflicts with the release; run this again"
  next="$(git commit-tree "$merged_tree" -p "$next" -p "$prepared" -m "Merge $tag into develop")"
fi
[[ "$(git rev-parse -q --verify "refs/tags/$tag^{commit}" || echo "$release")" == "$release" ]] || fail "a local tag $tag points elsewhere; delete it with: git tag -d $tag"
git show-ref --verify --quiet "refs/tags/$tag" || git tag -a "$tag" -m "Release $tag" "$release"
git push --atomic origin "$release:refs/heads/main" "$next:refs/heads/develop" "refs/tags/$tag" ":refs/heads/$candidate"
gh release edit "$tag" --draft=false --latest >/dev/null || fail "$tag is pushed, but its release is still a draft. Publish it with: gh release edit $tag --draft=false --latest"

say "Released: $(gh release view "$tag" --json url --jq .url)"
echo "Update your checkout with: git pull"
