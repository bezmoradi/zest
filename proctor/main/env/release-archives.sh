#!/bin/sh
set -eu
umask 022
LC_ALL=C
export LC_ALL

usage() {
	echo "usage: proctor/main/env/release-archives.sh FOLDER" >&2
	echo "  writes the stand-in release v$version that the GitHub simulator serves: four archives and their SHA256SUMS" >&2
	exit 2
}

version=999.0.0
[ $# -eq 1 ] || usage
[ -d "$1" ] || usage
out=$(cd "$1" && pwd -P)

if command -v sha256sum >/dev/null 2>&1; then
	sum() { sha256sum "$@"; }
else
	sum() { shasum -a 256 "$@"; }
fi
if tar --version 2>/dev/null | grep -q 'GNU tar'; then
	set -- --format=ustar --owner=0 --group=0 --numeric-owner --no-recursion
else
	set -- --format=ustar --uid 0 --gid 0 --uname root --gname root --no-xattrs --no-acls --no-fflags --no-recursion
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/zest-release-archives.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
for target in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
	name="zest-$version-$target"
	pkg="$tmp/$name"
	mkdir "$pkg"
	printf '#!/bin/sh\necho "zest v%s"\n' "$version" >"$pkg/zest"
	printf 'A stand-in for the LICENSE of the release v%s that the Proctor specs install.\n' "$version" >"$pkg/LICENSE"
	printf 'A stand-in for the NOTICES.txt of the release v%s for %s.\n' "$version" "$target" >"$pkg/NOTICES.txt"
	chmod 0755 "$pkg/zest"
	chmod 0644 "$pkg/LICENSE" "$pkg/NOTICES.txt"
	(cd "$pkg" && sum zest LICENSE NOTICES.txt >SHA256SUMS && chmod 0644 SHA256SUMS)
	TZ=UTC0 touch -t 200001010000 "$pkg" "$pkg/zest" "$pkg/LICENSE" "$pkg/NOTICES.txt" "$pkg/SHA256SUMS"
	COPYFILE_DISABLE=1 tar "$@" -C "$tmp" -cf - "$name/" "$name/zest" "$name/LICENSE" "$name/NOTICES.txt" "$name/SHA256SUMS" | gzip -n -9 >"$out/$name.tar.gz"
	echo "wrote $out/$name.tar.gz"
done
(cd "$out" && sum "zest-$version-"*.tar.gz >SHA256SUMS)
echo "wrote $out/SHA256SUMS"
