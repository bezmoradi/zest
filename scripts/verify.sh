#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
[ $# = 0 ] || {
	echo "usage: scripts/verify.sh" >&2
	echo "  runs every check this machine can run, and exits 0 only when all of them ran and passed" >&2
	exit 2
}
tmp=$(mktemp -d "${TMPDIR:-/tmp}/verify.XXXXXX") || exit 2
trap 'rm -rf "$tmp"' EXIT
trap 'echo "verify: interrupted, so nothing is proven"; exit 1' HUP INT TERM
changes=$(git status --porcelain --untracked-files=all) || exit 2
system=$(uname -s)
incomplete=

no_docker=
docker info >/dev/null 2>&1 || no_docker="Docker doesn't answer"
no_proctor=
command -v proctor >/dev/null || no_proctor="proctor isn't on PATH"
no_commit=
[ -z "$changes" ] || no_commit="it builds the last commit, and this checkout has changes that aren't committed"
no_vm=$no_docker
[ "$system" != Darwin ] || no_vm="its scenario ish-10 can't pass on a Mac; GitHub runs this suite"
no_modes=$no_docker
[ "$system" != Darwin ] || no_modes="its scenarios with read-only files can't pass on a Mac; GitHub runs this suite"

result() {
	printf '%-8s %s\n' "$1" "$2" | tee -a "$tmp/results"
}

run() {
	reason=$1
	shift
	if [ -n "$reason" ]; then
		incomplete=1
		result "NOT RUN" "$* ($reason)"
		return
	fi
	if "$@" >"$tmp/log" 2>&1 </dev/null; then
		result PASS "$*"
		return
	fi
	incomplete=1
	cat "$tmp/log"
	result FAIL "$*"
}

run "" sh scripts/lint.sh tests
run "" sh scripts/check-files.sh
run "" sh scripts/lint.sh spelling
for name in actionlint zizmor shell markdown links secrets; do
	run "$no_docker" sh scripts/lint.sh "$name"
done
for name in comments required pins instructions changelog settings commands suites go rules; do
	run "" sh scripts/lint.sh "$name"
done
for name in modules cross vulnerabilities; do
	run "" sh scripts/check-go.sh "$name"
done
run "" sh scripts/check-arch.sh
run "" sh scripts/check-build.sh
run "$no_commit" sh scripts/rehearse-release.sh
run "$no_proctor" make --no-print-directory proctor
run "${no_proctor:-$no_modes}" make --no-print-directory proctor-container
[ "$system" != Darwin ] || run "$no_proctor" make --no-print-directory proctor-macos
run "${no_proctor:-$no_vm}" make --no-print-directory proctor-docker

echo
echo "verify: $(git rev-parse HEAD)"
[ -z "$changes" ] || echo "verify: with changes that aren't committed"
cat "$tmp/results"
[ "$system" = Darwin ] || echo "Only a Mac can run: make proctor-macos"
echo "Only GitHub can run: the authoritative Proctor run, Linked issue, Breaking label, Workflow guard and Claude's review"
[ -z "$incomplete" ] || {
	echo "verify: not everything ran and passed; repeat a line's command to see one check alone"
	exit 1
}
echo "verify: everything ran and passed"
