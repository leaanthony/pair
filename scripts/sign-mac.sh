#!/usr/bin/env bash
# Signs a release's files for the Mac with the Developer ID in this Mac's keychain, and has
# Apple notarise them, so that macOS opens them without a warning. Run it when the release
# has all its files, those of PAIR Studio too, and before it becomes the latest:
#
#     scripts/sign-mac.sh v1.3.1
#
# Apple wants to know who asks. Tell this Mac once, with an app-specific password from
# account.apple.com:
#
#     xcrun notarytool store-credentials pair --team-id 94MP6PY7V9 --apple-id you@example.com
set -euo pipefail
tag=$1
repo=leaanthony/pair
app="PAIR Studio.app"
files=pair-studio-darwin-arm64
commands="pair-darwin-amd64 pair-darwin-arm64"

not_latest() {
  local latest
  latest=$(gh api "repos/$repo/releases/latest" --jq .tag_name)
  if [[ $latest == "$tag" ]]; then
    echo "$tag is the latest release. Its files must not change any more." >&2
    exit 1
  fi
}
not_latest
identity=$(security find-identity -v -p codesigning | awk '/Developer ID Application/ { print $2; exit }')
sign() { codesign --force --timestamp --sign "$identity" "$@"; }
# notarytool also ends well when Apple says no.
notarise() {
  xcrun notarytool submit "$1" --keychain-profile pair --wait --output-format json > answer.json
  if [[ $(plutil -extract status raw answer.json) != Accepted ]]; then
    xcrun notarytool log "$(plutil -extract id raw answer.json)" --keychain-profile pair >&2
    exit 1
  fi
}

work=$(mktemp -d)
trap 'hdiutil detach -quiet "$work/disk" 2> /dev/null || true; rm -rf "$work"' EXIT
cd "$work"
gh release download "$tag" --repo "$repo" --pattern '*darwin*' --pattern '*SHA256SUMS'
cat ./*SHA256SUMS | shasum -a 256 --check --ignore-missing

# The app and the command. The app gets Apple's ticket put in. A command has no room for
# one, so macOS asks Apple about it.
mkdir all
ditto -xk $files.zip all
sign --options runtime "all/$app"
for name in $commands; do
  mkdir "all/$name"
  tar xzf "$name.tar.gz" -C "all/$name"
  sign --options runtime --identifier com.leaanthony.pair "all/$name/pair"
done
ditto -ck all all.zip
notarise all.zip
xcrun stapler staple "all/$app"

# The disk image stays as it is, but for the app in it.
hdiutil convert -quiet $files.dmg -format UDRW -o open.dmg
hdiutil attach -quiet -nobrowse -mountpoint "$work/disk" open.dmg
rm -r "disk/$app"
ditto "all/$app" "disk/$app"
hdiutil detach -quiet "$work/disk"
hdiutil convert -quiet open.dmg -format UDZO -imagekey zlib-level=9 -ov -o $files.dmg
sign $files.dmg
notarise $files.dmg
xcrun stapler staple $files.dmg

# What a Mac says that has never seen them.
spctl --assess --type execute -v "all/$app"
spctl --assess --type open --context context:primary-signature -v $files.dmg
for name in $commands; do
  codesign --verify --strict --check-notarization -R=notarized -v "all/$name/pair"
done

rm $files.zip
(cd all && zip -qry "../$files.zip" "$app")
for name in $commands; do
  tar czf "$name.tar.gz" --no-xattrs --uid 0 --gid 0 --uname root --gname root -C "all/$name" LICENSE README.md pair
done
shasum -a 256 -- *darwin* > new
for list in *SHA256SUMS; do
  awk 'FNR == NR { sum[$2] = $1; next } { print ($2 in sum ? sum[$2] : $1) "  " $2 }' new "$list" > changed
  mv changed "$list"
done
not_latest # Apple may have taken a while.
gh release upload "$tag" --repo "$repo" --clobber ./*darwin* ./*SHA256SUMS
