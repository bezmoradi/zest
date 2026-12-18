#!/bin/sh
set -eu

version='@VERSION@'
sha256_linux_amd64='@SHA256_LINUX_AMD64@'
sha256_linux_arm64='@SHA256_LINUX_ARM64@'
sha256_darwin_amd64='@SHA256_DARWIN_AMD64@'
sha256_darwin_arm64='@SHA256_DARWIN_ARM64@'

repo=bezmoradi/zest
latest="https://github.com/$repo/releases/latest/download/install.sh"
base="https://github.com/$repo/releases/download/v$version"
max_link_hops=40
LC_ALL=C
export LC_ALL

tmp=
stage=

stop() {
	printf 'Install stopped: %s\n' "$1" >&2
	exit 1
}

cleanup() {
	[ -z "$stage" ] || rm -rf "$stage"
	[ -z "$tmp" ] || rm -rf "$tmp"
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sum=$(sha256sum "$1") || return 1
	else
		sum=$(shasum -a 256 "$1") || return 1
	fi
	printf '%s\n' "${sum%% *}"
}

check_sums() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum -c SHA256SUMS >/dev/null 2>&1
	else
		shasum -a 256 -c SHA256SUMS >/dev/null 2>&1
	fi
}

main() {
	exec </dev/null
	case $version$sha256_linux_amd64$sha256_linux_arm64$sha256_darwin_amd64$sha256_darwin_arm64 in
	*@*) stop "this is the template in the repository, not a release's script. Install with: curl -fsSL $latest | sh" ;;
	esac

	system=$(uname -s)
	machine=$(uname -m)
	case $system in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) os= ;;
	esac
	case $machine in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) arch= ;;
	esac
	if [ "$os-$arch" = darwin-amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then
		arch=arm64
	fi
	if [ -z "$os" ] || [ -z "$arch" ]; then
		stop "this is $system on $machine, and Zest's releases are built only for linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64. On Windows, run this inside WSL 2."
	fi
	case $os-$arch in
	linux-amd64) want=$sha256_linux_amd64 ;;
	linux-arm64) want=$sha256_linux_arm64 ;;
	darwin-amd64) want=$sha256_darwin_amd64 ;;
	darwin-arm64) want=$sha256_darwin_arm64 ;;
	esac

	command -v curl >/dev/null 2>&1 || stop "curl isn't installed. Install curl and run this again."
	command -v tar >/dev/null 2>&1 || stop "tar isn't installed. Install tar and run this again."
	if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
		stop "neither sha256sum nor shasum is installed, so the download can't be checked. Install coreutils (or perl's shasum) and run this again."
	fi

	if [ -n "${ZEST_INSTALL_DIR:-}" ]; then
		dir=$ZEST_INSTALL_DIR
	elif [ -n "${HOME:-}" ]; then
		dir=$HOME/.local/bin
	else
		stop "HOME isn't set. Set ZEST_INSTALL_DIR to the folder to install into."
	fi
	case $dir in
	/*) ;;
	*) dir="$(pwd)/$dir" ;;
	esac

	trap cleanup EXIT
	trap 'exit 1' HUP INT TERM
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/zest-install.XXXXXX" 2>/dev/null) || stop "couldn't make a temporary folder."

	name="zest-$version-$os-$arch"
	archive="$tmp/$name.tar.gz"
	echo "Downloading $base/$name.tar.gz"
	curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$archive" "$base/$name.tar.gz" || stop "couldn't download $base/$name.tar.gz; nothing in $dir was changed."
	if ! got=$(sha256_of "$archive") || [ "$got" != "$want" ]; then
		stop "$name.tar.gz doesn't match the SHA-256 this script carries, so nothing in $dir was changed."
	fi
	mkdir "$tmp/x" || stop "couldn't make a folder in $tmp."
	tar -xzf "$archive" -C "$tmp/x" --no-same-owner || stop "couldn't unpack $name.tar.gz; nothing in $dir was changed."
	pkg="$tmp/x/$name"
	[ -f "$pkg/SHA256SUMS" ] || stop "$name.tar.gz holds no $name/SHA256SUMS; nothing in $dir was changed."
	if grep -Evx '[0-9a-f]{64}  [A-Za-z0-9._-]+' "$pkg/SHA256SUMS" >/dev/null; then
		stop "$name/SHA256SUMS has a line that isn't a SHA-256 and a file name; nothing in $dir was changed."
	fi
	(cd "$pkg" && check_sums) || stop "the files in $name.tar.gz don't match its SHA256SUMS; nothing in $dir was changed."
	grep -Eqx '[0-9a-f]{64}  zest' "$pkg/SHA256SUMS" || stop "$name/SHA256SUMS doesn't list zest; nothing in $dir was changed."
	if [ -L "$pkg/zest" ] || [ ! -f "$pkg/zest" ] || [ ! -x "$pkg/zest" ]; then
		stop "zest in $name.tar.gz isn't a program; nothing in $dir was changed."
	fi
	got=$("$pkg/zest" version 2>/dev/null) || stop "the downloaded zest doesn't run from $tmp; if TMPDIR doesn't allow running programs, set it to a folder that does. Nothing in $dir was changed."
	[ "$got" = "zest v$version" ] || stop "the downloaded zest reports '$got', not version v$version; nothing in $dir was changed."

	mkdir -p "$dir" 2>/dev/null || stop "couldn't make the folder $dir."
	if [ -d "$dir/zest" ]; then
		stop "$dir/zest is a folder or a link to one; move it away and run this again. Nothing in $dir was changed."
	fi
	target="$dir/zest"
	hops=0
	while [ -L "$target" ]; do
		hops=$((hops + 1))
		[ "$hops" -le "$max_link_hops" ] || stop "$dir/zest is a chain of more than $max_link_hops links; nothing in $dir was changed."
		link=$(readlink "$target") || stop "couldn't read the link $target; nothing in $dir was changed."
		case $link in
		/*) target=$link ;;
		*) target="$(dirname "$target")/$link" ;;
		esac
	done
	into=$(dirname "$target")
	stage=$(mktemp -d "$into/.zest-install.XXXXXX" 2>/dev/null) || stop "couldn't write in $into; nothing in it was changed."
	if ! cp "$pkg/zest" "$stage/zest" || ! chmod 0755 "$stage/zest"; then
		stop "couldn't copy zest into $into; nothing in it was changed."
	fi
	mv -f "$stage/zest" "$target" || stop "couldn't move zest into place in $into; nothing in it was changed."
	rm -rf "$stage"
	stage=

	if [ "$target" = "$dir/zest" ]; then
		echo "Installed Zest v$version for $os/$arch in $dir/zest"
	else
		echo "Installed Zest v$version for $os/$arch in $target, which $dir/zest links to"
	fi
	installed=$("$dir/zest" version) || stop "$dir/zest doesn't run."
	echo "$dir/zest version: $installed"
	command -v bash >/dev/null 2>&1 || echo "Note: bash isn't on PATH, and Zest runs the model's commands with bash. Install bash before you use Zest."
	case ":${PATH:-}:" in
	*":$dir:"*) ;;
	*) echo "$dir isn't on PATH; add it in your shell's profile: export PATH=\"$dir:\$PATH\"" ;;
	esac
	echo "This script checked the download against the SHA-256 it carries, which catches a damaged download but not a replaced release."
	echo "To check that the release came from Zest's release workflow, with a signed-in gh: curl -fsSLO $base/$name.tar.gz && gh attestation verify $name.tar.gz -R $repo --signer-workflow $repo/.github/workflows/release.yml --source-ref refs/tags/v$version"
}

main "$@"
