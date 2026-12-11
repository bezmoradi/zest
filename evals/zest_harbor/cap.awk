BEGIN {
	total = 0
	stopped = 0
}

{
	print
	fflush()
	if ($0 ~ /^\{"schema_version":[0-9]+,"type":"usage",/) {
		total += field("input_tokens") + field("output_tokens") + field("cache_read_tokens") + field("cache_write_5m_tokens") + field("cache_write_1h_tokens")
		if (!stopped && total >= cap) {
			stopped = 1
			stop()
		}
	}
}

END {
	printf "{\"token_cap\":%d,\"total_tokens\":%d,\"stopped\":%s}\n", cap, total, (stopped ? "true" : "false") > capfile
	close(capfile)
}

function field(name, prefix) {
	prefix = "\"" name "\":"
	if (match($0, prefix "[0-9]+")) {
		return substr($0, RSTART + length(prefix), RLENGTH - length(prefix)) + 0
	}
	return 0
}

function stop(pid) {
	pid = ""
	getline pid < pidfile
	close(pidfile)
	if (pid ~ /^[0-9]+$/) {
		system("kill -INT " pid " 2>/dev/null; (sleep 20; kill -KILL " pid " 2>/dev/null) >/dev/null 2>&1 &")
	}
}
