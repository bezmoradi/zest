#!/bin/sh
set -eu
umask 077
dir=${1:?usage: fixtures.sh SESSIONS_DIR ROOT}
root=${2:?usage: fixtures.sh SESSIONS_DIR ROOT}
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
old=2020-01-01T00:00:00Z
mkdir -p "$dir"
chmod 0700 "$dir"

tools='{"name":"bash","description":"Runs a command with bash.","input_schema":"{\"type\":\"object\",\"properties\":{\"command\":{\"type\":\"string\"}},\"required\":[\"command\"],\"additionalProperties\":false}","native":"shell"}'

header() {
	printf '{"schema_version":%s,"type":"header","web_access":true,"session_id":"%s","created":"%s","root":"%s","model":"claude-opus-5-5","provider":"anthropic","shell_path":"/bin/bash","shell_version":"5.2.0(1)-release","zest_version":"v0.0.0-fixture","system":"Fixture system prompt for %s.","tools":[%s]}\n' \
		"$1" "$2" "$3" "$root" "$2" "$tools"
}

entry() {
	parent=
	[ "$1" -gt 1 ] && parent="e$(($1 - 1))"
	printf '{"seq":%s,"id":"e%s","parent_id":"%s","time":"%s","type":"%s","run_id":"r1"%s}\n' "$1" "$1" "$parent" "$2" "$3" "$4"
}

user() {
	entry "$1" "$2" user_message ",\"text\":\"$3\""
}

call_block() {
	printf '{"kind":"tool_call","call_id":"%s","name":"bash","input":"{\\"command\\":\\"%s\\"}"}' "$1" "$2"
}

assistant_calls() {
	entry "$1" "$2" assistant_message ",\"blocks\":[$3],\"stop\":{\"kind\":\"tool_use\",\"raw\":\"tool_use\"},\"usage\":{\"input_tokens\":10,\"output_tokens\":5},\"disposition\":\"kept\""
}

assistant_text() {
	entry "$1" "$2" assistant_message ",\"blocks\":[{\"kind\":\"text\",\"text\":\"$3\"}],\"stop\":{\"kind\":\"finished\",\"raw\":\"end_turn\"},\"usage\":{\"input_tokens\":10,\"output_tokens\":5},\"disposition\":\"kept\""
}

run_completed() {
	entry "$1" "$2" run_completed ',"reason":"finished","exit_code":0'
}

requested() {
	entry "$1" "$now" tool_requested ",\"call_id\":\"$2\",\"tool\":\"bash\",\"action\":{\"kind\":\"command\",\"command\":\"$3\"}"
}

approved() {
	entry "$1" "$now" approval_resolved ",\"call_id\":\"$2\",\"allowed\":true,\"source\":\"autopilot\""
}

started() {
	entry "$1" "$now" tool_started ",\"call_id\":\"$2\""
}

launched() {
	entry "$1" "$now" tool_launched ",\"call_id\":\"$2\",\"pgid\":999999,\"start_time\":\"2026-01-01T00:00:00.123456Z\""
}

completed() {
	entry "$1" "$now" tool_completed ",\"call_id\":\"$2\",\"result\":{\"status\":\"completed\",\"exit_code\":0,\"truncated\":false,\"content\":\"exit code: 0\\nstdout: empty\\nstderr: empty\",\"is_error\":false}"
}

write() {
	cat >"$dir/$1.part"
	chmod 0600 "$dir/$1.part"
	mv -f "$dir/$1.part" "$dir/$1.jsonl"
}

conversation() {
	header 8 "$1" "$now"
	user 1 "$now" "Fixture prompt for $1."
	assistant_calls 2 "$now" "$(call_block "toolu_$2_1" "touch m$2")"
}

{
	header 8 f15a-assistant "$now"
	user 1 "$now" "Fixture prompt for f15a-assistant."
	assistant_calls 2 "$now" "$(call_block toolu_f15a_1 "touch m15a-one"),$(call_block toolu_f15a_2 "touch m15a-two")"
} | write f15a-assistant

{
	conversation f15f-requested f15f_requested
	requested 3 toolu_f15f_requested_1 "touch mf15f_requested"
} | write f15f-requested

{
	conversation f15f-approved f15f_approved
	requested 3 toolu_f15f_approved_1 "touch mf15f_approved"
	approved 4 toolu_f15f_approved_1
} | write f15f-approved

{
	conversation f15f-started f15f_started
	requested 3 toolu_f15f_started_1 "touch mf15f_started"
	approved 4 toolu_f15f_started_1
	started 5 toolu_f15f_started_1
} | write f15f-started

{
	conversation f15f-launched f15f_launched
	requested 3 toolu_f15f_launched_1 "touch mf15f_launched"
	approved 4 toolu_f15f_launched_1
	started 5 toolu_f15f_launched_1
	launched 6 toolu_f15f_launched_1
} | write f15f-launched

{
	conversation f15f-completed f15f_completed
	requested 3 toolu_f15f_completed_1 "touch mf15f_completed"
	approved 4 toolu_f15f_completed_1
	started 5 toolu_f15f_completed_1
	launched 6 toolu_f15f_completed_1
	completed 7 toolu_f15f_completed_1
} | write f15f-completed

for op in stop output; do
	{
		header 8 "f15f-shell-$op" "$now"
		user 1 "$now" "Fixture prompt for f15f-shell-$op."
		assistant_calls 2 "$now" "{\"kind\":\"tool_call\",\"call_id\":\"toolu_f15f_shell_${op}_1\",\"name\":\"shell_$op\",\"input\":\"{\\\"id\\\":\\\"bg1\\\"}\"}"
		entry 3 "$now" tool_requested ",\"call_id\":\"toolu_f15f_shell_${op}_1\",\"tool\":\"shell_$op\",\"action\":{\"kind\":\"shell\",\"operation\":\"$op\",\"id\":\"bg1\"}"
		approved 4 "toolu_f15f_shell_${op}_1"
		started 5 "toolu_f15f_shell_${op}_1"
	} | write "f15f-shell-$op"
done

{
	header 8 f15g-edit "$now"
	user 1 "$now" "Fixture prompt for f15g-edit."
	assistant_calls 2 "$now" '{"kind":"tool_call","call_id":"toolu_f15g_1","name":"edit","input":"{\"path\":\"f15g-edit.txt\",\"old_text\":\"\",\"new_text\":\"written by f15g\"}"}'
	entry 3 "$now" tool_requested ",\"call_id\":\"toolu_f15g_1\",\"tool\":\"edit\",\"action\":{\"kind\":\"edit\",\"path\":\"$root/f15g-edit.txt\",\"location\":\"inside\",\"create\":true,\"old_text\":\"\",\"new_text\":\"written by f15g\"}"
	approved 4 toolu_f15g_1
	started 5 toolu_f15g_1
	entry 6 "$now" edit_writing ',"call_id":"toolu_f15g_1","before_sha256":"","after_sha256":"8b2a1c3f00000000000000000000000000000000000000000000000000000000"'
} | write f15g-edit

{
	header 8 f15f-half "$now"
	user 1 "$now" "Fixture prompt for f15f-half."
	assistant_calls 2 "$now" "$(call_block toolu_f15f_half_1 "touch mf15f_half_one"),$(call_block toolu_f15f_half_2 "touch mf15f_half_two")"
	entry 3 "$now" recovery ',"call_id":"toolu_f15f_half_1","state":"none","pending":false,"result":{"status":"not_run","not_run_reason":"interrupted","truncated":false,"content":"Not run (interrupted): fixture recovery record for call one.","is_error":true}'
} | write f15f-half

{
	header 8 f15e-torn "$now"
	user 1 "$now" "Fixture prompt for f15e-torn."
	assistant_text 2 "$now" "Earlier answer for f15e-torn."
	run_completed 3 "$now"
	printf '{"seq":4,"id":"e4","parent_id":"e3","time":"%s","type":"user_mes' "$now"
} | write f15e-torn

{
	header 8 f15e-corrupt "$now"
	user 1 "$now" "Fixture prompt for f15e-corrupt."
	printf '{"seq":2,"id":"e2","parent_id":"e1","time":"%s","type":"assistant_message","blocks":[{"kind":\n' "$now"
	run_completed 3 "$now"
} | write f15e-corrupt

{
	header 8 f15e-gap "$now"
	user 1 "$now" "Fixture prompt for f15e-gap."
	assistant_text 2 "$now" "Earlier answer for f15e-gap."
	entry 4 "$now" run_completed ',"reason":"finished","exit_code":0'
} | write f15e-gap

{
	header 8 f15e-hook-text "$now"
	user 1 "$now" "Fixture prompt for f15e-hook-text."
	assistant_text 2 "$now" "Earlier answer for f15e-hook-text."
	entry 3 "$now" hook_run ',"text":"Injected message for f15e-hook-text.","hook":{"event":"turn_end","command":["true"],"status":"passed","exit_code":0,"truncated":false,"output":""}'
	run_completed 4 "$now"
} | write f15e-hook-text

{
	header 9 f15e-newer "$now"
	user 1 "$now" "Fixture prompt for f15e-newer."
} | write f15e-newer

{
	header 8 f21-old "$old"
	user 1 "$old" "Fixture prompt for f21-old."
	assistant_text 2 "$old" "Old answer for f21-old."
	run_completed 3 "$old"
} | write f21-old

{
	header 8 f21-open "$old"
	user 1 "$old" "Fixture prompt for f21-open."
	assistant_text 2 "$old" "Old answer for f21-open."
	run_completed 3 "$old"
} | write f21-open

{
	header 8 f31-by-hand "$now"
	user 1 "$now" "Fixture prompt for f31-by-hand."
	assistant_text 2 "$now" "Earlier answer for f31-by-hand."
	run_completed 3 "$now"
} | write f31-by-hand

{
	header 8 fui-resume "$now"
	user 1 "$now" "Fixture prompt for fui-resume."
	assistant_text 2 "$now" 'Earlier answer for fui-resume \u001b]52;c;Zm9v\u0007 done.'
	run_completed 3 "$now"
} | write fui-resume

{
	header 8 fui-switch-a "$now"
	user 1 "$now" "Fixture prompt for fui-switch-a."
	assistant_text 2 "$now" "Earlier answer for fui-switch-a."
	run_completed 3 "$now"
} | write fui-switch-a

{
	header 8 fui-switch-b "$now"
	user 1 "$now" "Fixture prompt for fui-switch-b."
	assistant_text 2 "$now" "Earlier answer for fui-switch-b."
	run_completed 3 "$now"
} | write fui-switch-b

{
	root=/nonexistent/fui-elsewhere-root
	header 8 fui-elsewhere "$now"
	user 1 "$now" "Fixture prompt for fui-elsewhere."
	assistant_text 2 "$now" "Earlier answer for fui-elsewhere."
	run_completed 3 "$now"
} | write fui-elsewhere

{
	header 1 f32-v1 "$now"
	user 1 "$now" "Fixture prompt for f32-v1."
	assistant_text 2 "$now" "Earlier answer for f32-v1."
	run_completed 3 "$now"
} | write f32-v1

{
	header 3 f32-v3 "$now"
	user 1 "$now" "Fixture prompt for f32-v3."
	assistant_text 2 "$now" "Earlier answer for f32-v3."
	run_completed 3 "$now"
} | write f32-v3

{
	header 9 f32-v9 "$now"
	user 1 "$now" "Fixture prompt for f32-v9."
	assistant_text 2 "$now" "Earlier answer for f32-v9."
	run_completed 3 "$now"
} | write f32-v9

printf '{"schema_version":1,"type":"header","session_id":"f33-damaged"}\n' | write f33-damaged
