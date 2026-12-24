#!/bin/sh
set -eu
[ $# -eq 4 ] || {
	echo "usage: scripts/release-notes.sh VERSION OWNER/REPO COMMIT OUTFILE" >&2
	exit 2
}
cd "$(dirname -- "$0")/.." || exit 2
version=$1
repo=$2
commit=$3
out=$4
tag="v$version"
page="https://github.com/$repo"
most=125000
work=$(mktemp -d "${TMPDIR:-/tmp}/release-notes.XXXXXX") || exit 2
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM

awk -v h="## $version (" 'index($0, h) == 1 { on = 1; next } on && /^## / { exit } on { print }' CHANGELOG.md |
	sed "s|](docs/|]($page/blob/$tag/docs/|g" >"$work/section.md"
grep -q '^- ' "$work/section.md" || {
	echo "release-notes: CHANGELOG.md has no entries under '## $version (…)'." >&2
	exit 1
}
earlier=$(awk -v h="## $version (" 'index($0, h) == 1 { on = 1; next } on && /^## / { print $2; exit }' CHANGELOG.md)
breaking='^- \*\*Breaking:\*\* '
if grep -q "$breaking" "$work/section.md"; then
	grep "$breaking" "$work/section.md" >"$work/breaking.md"
else
	echo "None since $earlier." >"$work/breaking.md"
fi
grep -v "$breaking" "$work/section.md" >"$work/changes.md" || true
fence='```'
workflow="$repo/.github/workflows/release.yml"
cat >"$work/install.md" <<EOF
Zest $tag for linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64; on Windows, use WSL 2 and the Linux build. Each archive holds \`zest\`, \`LICENSE\`, \`NOTICES.txt\` (the licences of what is built into it) and a \`SHA256SUMS\` of its files.

Install this version into \`~/.local/bin\` (or \`ZEST_INSTALL_DIR\`), without sudo, with curl, tar and sha256sum or shasum:

${fence}sh
curl -fsSL $page/releases/download/$tag/install.sh | sh
${fence}

The install script checks the archive for your platform against the SHA-256 it carries and the archive's own \`SHA256SUMS\`. That catches a damaged download, not a replaced release. What ties a download to this repository's release workflow is its attestation: download the archive for your platform, then check it with a signed-in \`gh\`, for example for linux/amd64:

${fence}sh
curl -fsSLO $page/releases/download/$tag/zest-$version-linux-amd64.tar.gz
gh attestation verify zest-$version-linux-amd64.tar.gz -R $repo --signer-workflow $workflow --source-ref refs/tags/$tag
${fence}

To check \`install.sh\` the same way before running it, download it and run \`gh attestation verify install.sh -R $repo --signer-workflow $workflow --source-ref refs/tags/$tag\`, then \`sh install.sh\`.

The archives, \`install.sh\`, \`SHA256SUMS\` and the notices carry build provenance signed keylessly with Sigstore by this repository's release workflow for $tag, from commit $commit.

SSE chunk handling and the allowlist classifier are checked by hand and by the classifier's corpus, not by automated fuzzing.
EOF

write_notes() {
	{
		printf '## Breaking changes\n\n'
		cat "$work/breaking.md"
		printf '\n## Changes\n'
		cat "$work/changes.md"
		printf '\n## Install\n\n'
		cat "$work/install.md"
	} >"$out"
	size=$(wc -c <"$out" | tr -d ' ')
}

write_notes
if [ "$size" -gt "$most" ]; then
	entries=$(grep -c '^- ' "$work/changes.md")
	printf '\nThe %s other changes are too long for this page: [CHANGELOG.md](%s/blob/%s/CHANGELOG.md) lists them under %s.\n' "$entries" "$page" "$tag" "$version" >"$work/changes.md"
	write_notes
fi
if [ "$size" -gt "$most" ]; then
	echo "release-notes: the notes of $version are $size bytes, and GitHub takes at most $most: shorten its breaking entries in CHANGELOG.md." >&2
	exit 1
fi
echo "release-notes: $size bytes of notes for $version"
