#!/usr/bin/env bash
set -euo pipefail

usage() {
	echo "usage: scripts/suite-part.sh plan PART PARTS PLAN_FILE" >&2
	echo "  shares the main suite's spec files out over PARTS runs, balanced by scenario count, and writes PART's share to PLAN_FILE; prints its specification IDs for proctor run --only" >&2
	echo "       scripts/suite-part.sh check PLAN_FILE REPORT" >&2
	echo "  requires the JSON report of that run to hold exactly the scenarios of the share, each passed or listed for another system" >&2
	exit 2
}

fail() {
	echo "::error::suite-part: $*" >&2
	exit 1
}

plan() {
	local part=$1 parts=$2 plan=$3
	[[ $part =~ ^[1-9][0-9]*$ && $parts =~ ^[1-9][0-9]*$ && $part -le $parts ]] || fail "there is no part '$part' of '$parts'."
	work=$(mktemp -d "${TMPDIR:-/tmp}/suite-part.XXXXXX")
	trap 'rm -rf "$work"' EXIT
	mkdir "$work/empty"
	proctor diff --base-dir "$work/empty" --head-dir . --config proctor/proctor.yaml --json >"$work/suite.json" ||
		fail "proctor diff couldn't list the suite's scenarios."
	jq --argjson part "$part" --argjson parts "$parts" '
		.diff.scenarios
		| length as $total
		| group_by(.file)
		| map({file: .[0].file, scenarios: map(.id)})
		| sort_by([-(.scenarios | length), .file])
		| reduce .[] as $spec ([range($parts) | {part: (. + 1), specs: [], count: 0}];
			min_by([.count, .part]).part as $least
			| .[$least - 1] |= (.specs += [$spec] | .count += ($spec.scenarios | length)))
		| .[$part - 1]
		| {part: $part, parts: $parts, total: $total,
			files: (.specs | map(.file) | sort),
			only: (.specs | map(.file | split("/") | last | rtrimstr(".yaml")) | sort),
			scenarios: (.specs | map(.scenarios[]) | sort)}' "$work/suite.json" >"$plan"
	jq -e '(.scenarios | length > 0) and (.only | all(test("^[a-z0-9][a-z0-9-]*$")))' "$plan" >/dev/null ||
		fail "part $part of $parts holds no scenario, or a spec file whose name isn't lower-case letters, digits and hyphens."
	jq -r '"suite-part: part \(.part) of \(.parts) holds \(.scenarios | length) of the suite'\''s \(.total) scenarios; spec files: \(.files | length)"' "$plan" >&2
	jq -r '.only | join(",")' "$plan"
}

check() {
	local plan=$1 report=$2 differences
	differences=$(jq -nr --slurpfile plans "$plan" --slurpfile reports "$report" '
		if ($plans | length) != 1 or ($reports | length) != 1 then error("the plan and the report must each hold one JSON value") else . end
		| $plans[0] as $plan
		| $reports[0]
		| ([.scenarios[].id] | unique) as $ran
		| (($plan.scenarios - $ran)[] | "\(.) didn'\''t run"),
			(($ran - $plan.scenarios)[] | "\(.) ran, but belongs to another part"),
			(.scenarios[] | select(.result != "PASS" and (.result != "NOT_RUN" or .reason != "os_not_listed")) | "\(.id) is \(.result)"),
			(if .selection.total != $plan.total then "Proctor counted \(.selection.total) scenarios in the suite, the plan \($plan.total)" else empty end),
			(if .exit_code != 0 then "the run ended with exit code \(.exit_code)" else empty end)') ||
		fail "couldn't read the plan or the report."
	[ -z "$differences" ] || fail "the run isn't part $(jq -r '"\(.part) of \(.parts)"' "$plan"): $(printf '%s' "$differences" | sed -n '1,20p' | paste -sd ';' -)"
	jq -r '"suite-part: part \(.part) of \(.parts) ran all \(.scenarios | length) of its scenarios"' "$plan"
}

case ${1:-} in
plan)
	[ $# -eq 4 ] || usage
	plan "$2" "$3" "$4"
	;;
check)
	[ $# -eq 3 ] || usage
	check "$2" "$3"
	;;
*) usage ;;
esac
