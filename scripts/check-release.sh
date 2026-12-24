#!/usr/bin/env bash
set -euo pipefail

binary_max_bytes=50331648

[ $# -eq 2 ] || {
	echo "usage: scripts/check-release.sh VERSION DIR" >&2
	echo "  checks the archives, notices and install.sh that scripts/release.sh VERSION DIR built" >&2
	exit 2
}
version=$1
dist=$(cd "$2" && pwd)
sums=$dist/SHA256SUMS
install=$dist/install.sh
unpacked=$(mktemp -d "${TMPDIR:-/tmp}/check-release.XXXXXX")
trap 'rm -rf "$unpacked"' EXIT
problems=0

problem() {
	echo "check-release: $*" >&2
	problems=$((problems + 1))
}

if command -v sha256sum >/dev/null 2>&1; then
	matches_sums() { (cd "$1" && sha256sum --strict -c SHA256SUMS); }
else
	matches_sums() { (cd "$1" && shasum -a 256 --strict -c SHA256SUMS); }
fi

listed_sum() {
	awk -v name="$1" 'NF == 2 && $2 == name { print $1 }' "$sums"
}

matches_sums "$dist" || problem "a file differs from SHA256SUMS"
for name in install.sh "zest-$version-NOTICES.txt"; do
	[[ $(listed_sum "$name") =~ ^[0-9a-f]{64}$ ]] || problem "SHA256SUMS doesn't list $name exactly once"
done
sh -n "$install" || problem "install.sh doesn't parse"
! grep '@[A-Z0-9_]*@' "$install" || problem "install.sh still holds a placeholder"
[ "$(grep -cxF "version='$version'" "$install")" = 1 ] || problem "install.sh doesn't carry version $version"

host=$(go env GOHOSTOS)-$(go env GOHOSTARCH)
for platform in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
	name=zest-$version-$platform
	sum=$(listed_sum "$name.tar.gz")
	[[ $sum =~ ^[0-9a-f]{64}$ ]] || {
		problem "SHA256SUMS doesn't list $name.tar.gz exactly once"
		continue
	}
	[ "$(grep -cxF "sha256_${platform/-/_}='$sum'" "$install")" = 1 ] || problem "install.sh doesn't carry the checksum of $name.tar.gz"
	tar -xzf "$dist/$name.tar.gz" -C "$unpacked" --no-same-owner || {
		problem "$name.tar.gz doesn't unpack"
		continue
	}
	folder=$unpacked/$name
	matches_sums "$folder" || problem "a file in $name.tar.gz differs from the archive's own SHA256SUMS"
	for file in zest LICENSE NOTICES.txt; do
		[ -s "$folder/$file" ] || problem "$name.tar.gz lacks $file"
	done
	[ -x "$folder/zest" ] || {
		problem "$name.tar.gz: zest isn't executable"
		continue
	}
	built=$(go version -m "$folder/zest" | awk '$1 == "build" && sub(/^GOOS=/, "", $2) { os = $2 } $1 == "build" && sub(/^GOARCH=/, "", $2) { arch = $2 } END { print os "-" arch }')
	[ "$built" = "$platform" ] || problem "$name.tar.gz: zest is built for $built"
	bytes=$(wc -c <"$folder/zest" | tr -d ' ')
	echo "$name: zest is $bytes bytes"
	[ "$bytes" -le "$binary_max_bytes" ] || problem "$name: zest is over binary_max_bytes in scripts/check-release.sh, $binary_max_bytes; find what grew before raising it"
	if [ "$platform" = "$host" ]; then
		got=$(ZEST_HOME="$unpacked/home" "$folder/zest" version)
		[ "$got" = "zest v$version" ] || problem "$name: zest reports '$got', not 'zest v$version'"
	fi
done

[ "$problems" -eq 0 ] || {
	echo "check-release: $problems problem(s)" >&2
	exit 1
}
echo "check-release: the archives of $version are complete and correct"
