#!/usr/bin/env bash
set -euo pipefail

usage() {
	echo "usage: scripts/require-run-passed.sh WORKFLOW_FILE JOB_NAME" >&2
	echo "  waits for the run WORKFLOW_FILE started for main's push of GITHUB_SHA and requires it, and its job JOB_NAME, to have passed" >&2
	exit 2
}

[ $# -eq 2 ] || usage
workflow=$1
job=$2
: "${GITHUB_SHA:?}" "${GITHUB_REPOSITORY:?}" "${RUNNER_TEMP:?}"
runs="$RUNNER_TEMP/$workflow-runs.json"
jobs="$RUNNER_TEMP/$workflow-jobs.json"

start=$(date +%s)
while :; do
	waited=$(($(date +%s) - start))
	gh api -X GET "repos/$GITHUB_REPOSITORY/actions/workflows/$workflow/runs" \
		-f head_sha="$GITHUB_SHA" -f event=push -f branch=main -f per_page=100 >"$runs"
	run=$(jq -c --arg sha "$GITHUB_SHA" --arg repo "$GITHUB_REPOSITORY" '[.workflow_runs[]
		| select(.head_sha == $sha and .event == "push" and .head_branch == "main" and .head_repository.full_name == $repo)]
		| max_by(.run_number) // empty' "$runs")
	if [ -z "$run" ]; then
		if [ "$waited" -ge 600 ]; then
			echo "::error::No $workflow run on main's push of $GITHUB_SHA. Tag a commit whose push to main ran .github/workflows/$workflow and passed."
			exit 1
		fi
		echo "No $workflow run for $GITHUB_SHA on main yet; waiting."
		sleep 30
		continue
	fi
	id=$(printf '%s' "$run" | jq -r '.id')
	url=$(printf '%s' "$run" | jq -r '.html_url')
	status=$(printf '%s' "$run" | jq -r '.status')
	conclusion=$(printf '%s' "$run" | jq -r '.conclusion // ""')
	if [ "$status" != completed ]; then
		if [ "$waited" -ge 5400 ]; then
			echo "::error::The $workflow run $url for $GITHUB_SHA is still $status after $((waited / 60)) minutes; re-run this release once it has passed."
			exit 1
		fi
		echo "The $workflow run $url for $GITHUB_SHA is $status; waiting."
		sleep 60
		continue
	fi
	break
done
if [ "$conclusion" != success ]; then
	echo "::error::The $workflow run $url for $GITHUB_SHA concluded '$conclusion', not success, so this commit isn't released."
	exit 1
fi
gh api -X GET "repos/$GITHUB_REPOSITORY/actions/runs/$id/jobs" -f filter=latest -f per_page=100 >"$jobs"
verdict=$(jq -r --arg name "$job" '[.jobs[] | select(.name == $name)] | if length == 1 then .[0].conclusion // "" else "missing" end' "$jobs")
if [ "$verdict" != success ]; then
	echo "::error::The $job job of the $workflow run $url for $GITHUB_SHA is '$verdict', not success, so this commit isn't released."
	exit 1
fi
echo "The $workflow run $url for $GITHUB_SHA passed, its $job job included."
