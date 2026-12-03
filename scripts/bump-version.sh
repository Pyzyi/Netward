#!/bin/sh
# Sets the version in every file that names it (not CHANGELOG.md and the
# release notes in docs/releases, which are written by hand or by the
# security-update workflow).
#   sh scripts/bump-version.sh 0.5.1 "Security update: Go 1.27.5."
set -eu
cd "$(dirname "$0")/.."
new=$1
changes=${2:-}
echo "$new" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || { echo "version must be x.y.z" >&2; exit 1; }
old=$(tr -d ' \n\r' < VERSION)
[ "$old" != "$new" ] || { echo "VERSION is already $new" >&2; exit 1; }
oldre=$(printf '%s' "$old" | sed 's/\./\\./g')

printf '%s\n' "$new" > VERSION
app=deploy/truenas/ix-dev/community/netward
sed -i "s/^app_version: .*/app_version: $new/" "$app/app.yaml"
# The chart version counts every change of the catalogue entry.
chart=$(sed -n 's/^version: //p' "$app/app.yaml")
sed -i "s/^version: .*/version: ${chart%.*}.$((${chart##*.} + 1))/" "$app/app.yaml"
sed -i "s/^\(    tag: \).*/\1$new/" "$app/ix_values.yaml"
sed -i -e "s#\(image: ghcr.io/pyzyi/netward:\)$oldre#\1$new#" -e "s/^\(  version: \)\"$oldre\"/\1\"$new\"/" deploy/casaos/Netward/docker-compose.yml
sed -i "s/\(placeholder: \)\"$oldre\"/\1\"$new\"/" .github/ISSUE_TEMPLATE/bug_report.yml
sed -i "s/\`$oldre\`/\`$new\`/" README.md
sed -i "s#netward:$oldre#netward:$new#" README.de.md
if [ -n "$changes" ]; then
  esc=$(printf '%s' "$changes" | sed 's/[&#\\]/\\&/g')
  sed -i "s#<Changes>.*</Changes>#<Changes>[b]$new[/b] $esc</Changes>#" deploy/unraid/netward.xml
fi

left=$(grep -rln --exclude-dir=.git --exclude-dir=node_modules --exclude-dir=releases --exclude=CHANGELOG.md --exclude=go.sum --exclude='package-lock.json' -F "$old" \
  VERSION deploy .github/ISSUE_TEMPLATE README.md README.de.md 2>/dev/null || true)
[ -z "$left" ] || { echo "still naming $old: $left" >&2; exit 1; }
echo "$old -> $new"
