#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
golangci_version=v2.15.0
typos_version=1.53.0
actionlint=docker.io/rhysd/actionlint:1.7.12@sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667
zizmor=ghcr.io/zizmorcore/zizmor:1.33.1@sha256:ecd3ffe6158de1322e05a044ed43749bee12b1dccb7e1a7859bc6ac4b2a1c516
shellcheck=docker.io/koalaman/shellcheck:v0.12.0@sha256:58f379f5dc85dd049c9795f66706745f7cf9c8638f5149f4a5b87c0d42de4149
markdownlint=docker.io/davidanson/markdownlint-cli2:v0.24.2@sha256:c768e94d8bb161c449bde28f60656929ca1f02c3010a405f65c9cac71563a889
lychee=docker.io/lycheeverse/lychee:0.24.2@sha256:e2d19e57cf6ab037026f20b8e449a1f30d9d7f81eef4194763aab2eab20bd28d
gitleaks=ghcr.io/gitleaks/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f
instructions_max_bytes=5200
root=$(pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/lint.XXXXXX") || exit 2
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

files() {
	git ls-files -co --exclude-standard -z -- "$@" >"$tmp/listed" || return 1
	xargs -0 sh -c 'for f; do [ ! -e "$f" ] || printf "%s\0" "$f"; done' sh <"$tmp/listed" >"$tmp/files"
	[ -s "$tmp/files" ] || {
		echo "lint: git lists no file for: $*"
		return 1
	}
}

offline() {
	docker run --rm --network none -v "$root:/repo:ro" -w /repo "$@"
}

on_files() {
	xargs -0 docker run --rm --network none -v "$root:/repo:ro" -w /repo "$@" <"$tmp/files"
}

repocheck() {
	check=$1
	shift
	go run -C tools/repocheck . "$check" "$root" "$@"
}

check_tests() {
	found=$(git ls-files -co --exclude-standard | grep -E '(^|/)testdata(/|$)|_test\.go$')
	[ -z "$found" ] || {
		printf '%s\n' "$found"
		echo "lint: Proctor specifications are the only tests, so no Go test file and no testdata folder"
		return 1
	}
}

check_spelling() {
	case $(uname -s)/$(uname -m) in
	Linux/x86_64) build=x86_64-unknown-linux-musl sum=e9f7ad767336661a22b4977e929bdb8fef3d3d1ddb630e0cace651058e762681 ;;
	Linux/aarch64) build=aarch64-unknown-linux-musl sum=836dc050ba38f728ec8ed35ecb6d47d2959a8a6a9f22003c2dac0e08e605f7e6 ;;
	Darwin/x86_64) build=x86_64-apple-darwin sum=5324d78ad8e0ee0579e515fdfb473c5730b5c76ebbc3da99832f5c48bd08e3b2 ;;
	Darwin/arm64) build=aarch64-apple-darwin sum=a4877e9ec7062dcd4115a65184c31452dbdc59f06e42c81e13a2230710d92717 ;;
	*)
		echo "lint: no typos download is pinned for $(uname -s)/$(uname -m)"
		return 1
		;;
	esac
	archive=$tmp/typos.tar.gz
	curl -fsSL --proto '=https' --retry 3 -o "$archive" "https://github.com/crate-ci/typos/releases/download/v$typos_version/typos-v$typos_version-$build.tar.gz" || return 1
	if command -v sha256sum >/dev/null; then got=$(sha256sum "$archive"); else got=$(shasum -a 256 "$archive"); fi
	[ "${got%% *}" = "$sum" ] || {
		echo "lint: the typos $typos_version download for $build has SHA-256 ${got%% *}, not $sum"
		return 1
	}
	tar -xzf "$archive" -C "$tmp" ./typos && files && xargs -0 "$tmp/typos" --isolated --config .typos.toml --format brief <"$tmp/files"
}

check_zizmor() {
	set -- "$zizmor" --config .github/zizmor.yml --collect all --strict-collection --no-progress --color never
	if [ -n "${GH_TOKEN:-}" ]; then
		docker run --rm -e GH_TOKEN -v "$root:/repo:ro" -w /repo "$@" .github
	else
		offline "$@" --offline .github
	fi
}

stage() {
	mkdir "$tmp/tree" && tar --null -T "$tmp/files" -cf "$tmp/tree.tar" && tar -xf "$tmp/tree.tar" -C "$tmp/tree"
}

check_markdown() {
	files '*.md' && stage && cp .markdownlint-cli2.yaml "$tmp/tree/" || return 1
	xargs -0 docker run --rm --network none -v "$tmp/tree:/tree:ro" -w /tree "$markdownlint" <"$tmp/files"
}

check_links() {
	files '*.md' || return 1
	xargs -0 sh -c 'for f; do printf "/repo/%s\0" "$f"; done' sh <"$tmp/files" >"$tmp/inputs"
	xargs -0 docker run --rm --network none -v "$root:/repo:ro" -w /var/empty "$lychee" --config /dev/null --offline --include-fragments --no-progress <"$tmp/inputs"
}

check_secrets() {
	missed=
	[ "$(git rev-parse --is-shallow-repository)" = false ] || {
		echo "lint: this clone lacks part of the history, so its secrets can't be looked for; run git fetch --unshallow"
		missed=1
	}
	history=$tmp/history
	git clone --quiet --bare "$root" "$history" && mkdir -p "$history/info" && echo '* diff' >"$history/info/attributes" || return 1
	docker run --rm --network none -v "$history:/history:ro" -v "$root/.gitleaks.toml:/gitleaks.toml:ro" -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0=/history "$gitleaks" git --config /gitleaks.toml --log-opts="--full-history -m HEAD" --ignore-gitleaks-allow --redact --verbose --no-banner --no-color /history || missed=1
	files . ':(exclude,glob)**/.gitleaksignore' && stage || return 1
	docker run --rm --network none -v "$root/.gitleaks.toml:/gitleaks.toml:ro" -v "$tmp/tree:/tree:ro" "$gitleaks" dir --config /gitleaks.toml --ignore-gitleaks-allow --redact --verbose --no-banner --no-color /tree || missed=1
	[ -z "$missed" ]
}

check_suites() {
	missed=
	found=$(grep -rnE '^ +os: ' proctor/main/specs | grep -v linux)
	[ -z "$found" ] || {
		printf '%s\n' "$found"
		echo "lint: CI runs the main suite on Linux and must run every scenario in it; move these to proctor/macos/"
		missed=1
	}
	numbers=$(sed -n 's/^### \(HC-[^:]*\):.*/\1/p' docs/hand-checks.md)
	[ -n "$numbers" ] || {
		echo "lint: docs/hand-checks.md has no heading like ### HC-06: ..."
		missed=1
	}
	found=$(printf '%s\n' "$numbers" | sort | uniq -d)
	[ -z "$found" ] || {
		printf '%s\n' "$found"
		echo "lint: two hand checks in docs/hand-checks.md have the same number; give the newer one the next free number"
		missed=1
	}
	repocheck timing || missed=1
	repocheck schemas || missed=1
	[ -z "$missed" ]
}

check_rules() {
	case ${1:-} in
	'') repocheck rules ;;
	all) repocheck rules-all ;;
	*)
		before=$(git rev-parse --verify --quiet --end-of-options "$1^{commit}") || {
			echo "lint: git knows no commit $1"
			return 1
		}
		mkdir "$tmp/before" && git archive -o "$tmp/before.tar" "$before" && tar -xf "$tmp/before.tar" -C "$tmp/before" || return 1
		repocheck rules-new "$tmp/before"
		;;
	esac
}

golangci() {
	run_as=$1 module=$2
	echo "golangci-lint: $module, $run_as"
	(cd "$module" && GOWORK=off go run -exec "env $run_as" "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$golangci_version" run --allow-parallel-runners --config "$root/.golangci.yml" ./...) || missed="$missed
  $module, $run_as"
}

check_go() {
	missed=
	host=$(sh scripts/go-modules.sh host) && wasm=$(sh scripts/go-modules.sh wasm) && flags=$(sh scripts/go-modules.sh wasm-flags) || return 1
	for m in $host; do
		golangci "GOOS=linux CGO_ENABLED=0" "$m"
		golangci "GOOS=darwin CGO_ENABLED=0" "$m"
	done
	for m in $wasm; do golangci "GOOS=wasip1 GOARCH=wasm GOFLAGS=$flags" "$m"; done
	[ -z "$missed" ] || {
		echo "lint: golangci-lint failed in:$missed"
		return 1
	}
	repocheck screens && repocheck typed
}

case ${1:-} in
tests) check_tests ;;
spelling) check_spelling ;;
actionlint) offline "$actionlint" ;;
zizmor) check_zizmor ;;
shell) files '*.sh' '.githooks/*' && on_files "$shellcheck" --norc -S warning ;;
markdown) check_markdown ;;
links) check_links ;;
secrets) check_secrets ;;
comments) git ls-files -co --exclude-standard | repocheck comments ;;
required) repocheck required ;;
pins) repocheck pins ;;
instructions) repocheck instructions "$instructions_max_bytes" ;;
changelog) repocheck changelog ;;
settings) repocheck settings ;;
commands) repocheck commands ;;
suites) check_suites ;;
go) check_go ;;
rules) check_rules "${2:-}" ;;
*)
	echo "usage: scripts/lint.sh tests|spelling|actionlint|zizmor|shell|markdown|links|secrets|comments|required|pins|instructions|changelog|settings|commands|suites|go|rules [all|COMMIT]" >&2
	exit 2
	;;
esac
