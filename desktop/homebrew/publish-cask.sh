#!/bin/sh
# publish-cask.sh <tag> <zip>: writes the airlock-desktop cask of release <tag>, whose app is <zip>,
# to Casks/ of the n2jsoft-public-org/homebrew-tap repository with GH_TOKEN (TAP_GITHUB_TOKEN). Without
# GH_TOKEN it publishes nothing, as GoReleaser skips the other casks.
set -eu

tag=$1
zip=$2
repo=n2jsoft-public-org/homebrew-tap
path=Casks/airlock-desktop.rb

if [ -z "${GH_TOKEN:-}" ]; then
	echo "TAP_GITHUB_TOKEN is not set: the airlock-desktop cask is not published"
	exit 0
fi

# The workflow runs this script even when GoReleaser failed: after the release was published (a
# publisher such as winget failing after it) the cask is due, before it the app's URL is missing.
if [ "$(gh release view "$tag" -R n2jsoft-public-org/airlock --json isDraft --jq .isDraft 2>/dev/null)" != false ]; then
	echo "release $tag is not published: the airlock-desktop cask is not published"
	exit 1
fi

sha256=$(shasum -a 256 "$zip" | cut -d ' ' -f 1)
cask=$(sed -e "s/@VERSION@/${tag#v}/g" -e "s/@SHA256@/$sha256/g" "$(dirname "$0")/airlock-desktop.rb")

# The contents API replaces a file given its blob sha; a first publication has none.
current=$(gh api "repos/$repo/contents/$path" --jq .sha 2>/dev/null || true)
set -- -X PUT "repos/$repo/contents/$path" -f message="airlock-desktop $tag" \
	-f content="$(printf '%s\n' "$cask" | base64 | tr -d '\n')"
if [ -n "$current" ]; then
	set -- "$@" -f sha="$current"
fi
gh api "$@" --jq .commit.html_url
