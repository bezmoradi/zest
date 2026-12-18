#!/usr/bin/env bash
set -euo pipefail

usage() {
	echo "usage: scripts/reuse-pr-verdict.sh WORKFLOW_FILE JOB_NAME" >&2
	echo "  decides whether main's push of GITHUB_SHA can reuse the passing JOB_NAME job of the WORKFLOW_FILE run of the pull request it merged, which tested the same file tree" >&2
	echo "  writes reuse=true and run_url, or reuse=false, to GITHUB_OUTPUT" >&2
	exit 2
}

[ $# -eq 2 ] || usage
workflow=$1
job=$2
: "${GITHUB_SHA:?}" "${GITHUB_REPOSITORY:?}" "${GITHUB_OUTPUT:?}" "${RUNNER_TEMP:?}"
work=$(mktemp -d "$RUNNER_TEMP/reuse-pr-verdict.XXXXXX")
trap 'rm -rf "$work"' EXIT

full_run() {
	echo "Running the whole suite: $1"
	echo "reuse=false" >>"$GITHUB_OUTPUT"
	exit 0
}

gh api -X GET "repos/$GITHUB_REPOSITORY/commits/$GITHUB_SHA/pulls" -f per_page=100 >"$work/pulls.json" ||
	full_run "couldn't list the pull requests of $GITHUB_SHA."
pr=$(jq -c --arg sha "$GITHUB_SHA" --arg repo "$GITHUB_REPOSITORY" '[.[]
	| select(.merged_at != null and .merge_commit_sha == $sha and .base.ref == "main"
		and .base.repo.full_name == $repo and .head.repo.full_name == $repo)]
	| if length == 1 then .[0] else empty end' "$work/pulls.json")
[ -n "$pr" ] || full_run "$GITHUB_SHA isn't the merge commit of exactly one pull request from a $GITHUB_REPOSITORY branch into main."
number=$(printf '%s' "$pr" | jq -r '.number')
head=$(printf '%s' "$pr" | jq -r '.head.sha')

gh api -X GET "repos/$GITHUB_REPOSITORY/actions/workflows/$workflow/runs" -f head_sha="$head" -f per_page=100 >"$work/runs.json" ||
	full_run "couldn't list the $workflow runs of pull request $number's head $head."
run=$(jq -c --arg sha "$head" --arg repo "$GITHUB_REPOSITORY" '[.workflow_runs[]
	| select(.head_sha == $sha and .head_repository.full_name == $repo
		and (.event == "pull_request" or .event == "pull_request_review"))]
	| max_by(.run_number) // empty' "$work/runs.json")
[ -n "$run" ] || full_run "pull request $number's head $head has no $workflow run."
id=$(printf '%s' "$run" | jq -r '.id')
attempt=$(printf '%s' "$run" | jq -r '.run_attempt')
url=$(printf '%s' "$run" | jq -r '.html_url')
status=$(printf '%s' "$run" | jq -r '.status')
conclusion=$(printf '%s' "$run" | jq -r '.conclusion // ""')
[ "$status" = completed ] && [ "$conclusion" = success ] ||
	full_run "pull request $number's latest $workflow run $url is '$status', concluded '$conclusion', not success."

gh api -X GET "repos/$GITHUB_REPOSITORY/actions/runs/$id/jobs" -f filter=latest -f per_page=100 >"$work/jobs.json" ||
	full_run "couldn't list the jobs of $url."
verdict=$(jq -r --arg name "$job" '[.jobs[] | select(.name == $name)] | if length == 1 then .[0].conclusion // "" else "missing" end' "$work/jobs.json")
[ "$verdict" = success ] || full_run "the $job job of $url is '$verdict', not success."

mkdir "$work/report"
gh run download "$id" -R "$GITHUB_REPOSITORY" -n "proctor-report-$attempt" -D "$work/report" ||
	full_run "couldn't download proctor-report-$attempt of $url."
report="$work/report/report-$attempt.json"
[ -f "$report" ] && [ ! -L "$report" ] || full_run "proctor-report-$attempt of $url holds no report-$attempt.json."
tested=$(jq -r --arg repo "$GITHUB_REPOSITORY" --arg id "$id" --arg attempt "$attempt" --arg head "$head" '
	if .result == "passed" and .mode == "authoritative"
		and .trust.workflow_identity.repository == $repo
		and .trust.workflow_identity.run_id == $id
		and .trust.workflow_identity.run_attempt == $attempt
		and .provenance.repository == $repo
		and .provenance.pr_head == $head
		and .provenance.tested_commit == .trust.workflow_identity.sha
		and (.provenance.tested_commit | type == "string" and test("^[0-9a-f]{40}$"))
	then .provenance.tested_commit else empty end' "$report") ||
	full_run "the report of $url isn't JSON jq can read."
[ -n "$tested" ] || full_run "the report of $url isn't a passing authoritative run of pull request $number's head $head in this run and attempt."

tested_tree=$(gh api "repos/$GITHUB_REPOSITORY/git/commits/$tested" --jq '.tree.sha') ||
	full_run "couldn't read the tree of $tested, the commit $url tested."
pushed_tree=$(gh api "repos/$GITHUB_REPOSITORY/git/commits/$GITHUB_SHA" --jq '.tree.sha') ||
	full_run "couldn't read the tree of $GITHUB_SHA."
[ -n "$tested_tree" ] && [ "$tested_tree" = "$pushed_tree" ] ||
	full_run "$url tested $tested, tree $tested_tree, but $GITHUB_SHA has tree $pushed_tree."

echo "Reusing the passing $job of $url: it tested $tested, whose tree $tested_tree is $GITHUB_SHA's, merged from pull request $number."
{
	echo "reuse=true"
	echo "run_url=$url"
} >>"$GITHUB_OUTPUT"
