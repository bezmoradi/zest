# Telemetry

Zest can send OpenTelemetry traces and metrics of what it does to a collector you run, such as the OpenTelemetry Collector, Jaeger, Grafana Tempo or Honeycomb. Each run, model request and tool call becomes a span named and described by the [GenAI semantic conventions](https://opentelemetry.io/docs/specs/semconv/gen-ai/), version 1.41.0, so tools that read those conventions show Zest's work without set-up of their own. Each session also gets a span of Zest's own, which the conventions have no operation for.

Telemetry is **off** until you name an endpoint. Zest sends OTLP over HTTP with protobuf, the only protocol it speaks.

## Turning it on

Either set the standard OpenTelemetry variables:

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=https://collector.example.com:4318
export OTEL_EXPORTER_OTLP_HEADERS="x-api-key=…"
zest
```

or the `[telemetry]` table of the [config file](config.md):

```toml
[telemetry]
endpoint = "https://collector.example.com:4318"
include_content = false

[telemetry.headers]
x-api-key = "…"
```

`endpoint` is the base URL: Zest sends traces to `/v1/traces` and metrics to `/v1/metrics` under it. The scheme decides TLS: `https` checks the collector's certificate against the system's roots, or against the certificates in the PEM file `OTEL_EXPORTER_OTLP_CERTIFICATE` names; `http` sends in the clear, so use it only for a collector on this machine or your own network. `zest config set telemetry.endpoint <url>` and `zest config set telemetry.include_content true` set those two keys; the headers you write by hand, so no value lands in your shell history.

What Zest reads, and which wins:

| Setting | From | Notes |
|---|---|---|
| Endpoint | `telemetry.endpoint`, else `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` and `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` (each used as written), else `OTEL_EXPORTER_OTLP_ENDPOINT` (with `/v1/traces` and `/v1/metrics` added) | Traces go out only when an endpoint for traces is known, and metrics only when one for metrics is: setting only the traces variable sends no metrics. |
| Headers | `telemetry.headers`, else `OTEL_EXPORTER_OTLP_HEADERS` and its per-signal forms | The config's headers replace the variables' headers. |
| Service | `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | `service.name` is `zest` unless you set it; `service.version` is Zest's version; `service.instance.id` is a random UUID made each time Zest starts, unless `OTEL_RESOURCE_ATTRIBUTES` sets it. Zest adds no host or process attributes. |
| Certificates | `OTEL_EXPORTER_OTLP_CERTIFICATE`, and `OTEL_EXPORTER_OTLP_CLIENT_CERTIFICATE` with `OTEL_EXPORTER_OTLP_CLIENT_KEY`, or their `TRACES` and `METRICS` forms, such as `OTEL_EXPORTER_OTLP_TRACES_CERTIFICATE`, which win for their signal | PEM files: the certificates to trust instead of the system's, and the certificate and key Zest shows a collector that asks for one. |
| Timeout | `OTEL_EXPORTER_OTLP_TIMEOUT`, or its `TRACES` and `METRICS` forms, such as `OTEL_EXPORTER_OTLP_TRACES_TIMEOUT`, which win for their signal | How long one export may take, in milliseconds: a whole number from 1 to 4294967295, 5000 when unset. When Zest exits, it waits at most 3 seconds, whatever this says. |
| Compression | `OTEL_EXPORTER_OTLP_COMPRESSION`, or its `TRACES` and `METRICS` forms, such as `OTEL_EXPORTER_OTLP_TRACES_COMPRESSION`, which win for their signal | `gzip` compresses what Zest sends; `none`, the same as unset, doesn't. |
| Sampling | `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | Every span is kept unless you set them. |
| Batching | `OTEL_BSP_*`, `OTEL_METRIC_EXPORT_INTERVAL` | Spans go out in batches, every 5 seconds by default; metrics every 60 seconds; both once more when Zest exits. |
| Off | `telemetry.enabled = false`, `OTEL_SDK_DISABLED=true`, or `OTEL_TRACES_EXPORTER=none` / `OTEL_METRICS_EXPORTER=none` for one signal | `OTEL_SDK_DISABLED` wins over the config file too. `telemetry.enabled = false` wins over everything: Zest sends nothing and refuses to start over none of these variables, which suits a shell that sets them for your own app. An endpoint variable that may hold a password or a token then stays out of the commands Zest starts. |

When an endpoint comes from the environment, the start says which signals Zest sends, where each goes and which variable named that address, since the variable may be meant for your project's own app; `OTEL_SDK_DISABLED=true` turns telemetry off. With no endpoint set, telemetry is off and the variables below aren't checked.

With an endpoint, Zest stops at startup with a clear message for a setting it can't honor: `OTEL_EXPORTER_OTLP_PROTOCOL` (or a per-signal form) other than `http/protobuf`, an `OTEL_*_EXPORTER` other than `otlp` or `none`, an `OTEL_EXPORTER_OTLP_TIMEOUT` (or a per-signal form) that isn't a number of milliseconds as in the table, an `OTEL_EXPORTER_OTLP_COMPRESSION` (or a per-signal form) other than `gzip` or `none`, and a `[telemetry]` value the [config rules](config.md) refuse, such as an endpoint with a user name or password: put credentials in `telemetry.headers`. The same goes for `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` or `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` holding anything but an `http` or `https` URL with a host, such as `ftp://…`, holding a query or fragment, and holding a user name or password, even one Zest wouldn't use: every command Zest runs gets these variables, so put credentials in `OTEL_EXPORTER_OTLP_HEADERS`, which it keeps from them. So does a certificate variable naming a file that Zest can't read or that holds no certificate, and a client certificate without its key or the other way round. Each of these stops Zest with exit code 2, as a config error does.

## What is sent

Spans, each but `zest session` with `gen_ai.operation.name`, and the attributes below:

| Span | Parent | Attributes |
|---|---|---|
| `zest session`, one per session (span kind internal), the root of a trace of its own | none | `gen_ai.agent.name`, `gen_ai.conversation.id` (the session's ID). It starts with the session's first run and ends when Zest exits, so it arrives only then, and not at all after a forced exit; a session left with `/new` or `/sessions` stays open until then too. Each run's span links to it. |
| `invoke_agent zest`, one per run (a prompt and everything Zest did for it) | none: each run is the root of its own trace, with a link to the session's span, so a run's trace is complete when the run ends and sampling keeps or drops runs, not whole sessions; for an [explore](explore.md) helper's run, the `execute_tool explore` span that started it, and for the [builder](builder.md)'s run, the `execute_tool build` span, in that run's trace. To see a session's runs together, group by `gen_ai.conversation.id`; to see those of one `/review`, group by `zest.run.parent_id` | `gen_ai.agent.name`, `gen_ai.agent.version` (Zest's version, as `service.version`), `gen_ai.provider.name` (`anthropic`, `openai`, `gcp.gemini`, `x_ai`, or the name of [a server you added](other-servers.md)), `gen_ai.request.model`, `gen_ai.conversation.id` (the session's ID), `zest.run.id`, `zest.run.end_reason`, `zest.run.exit_code`; for a run that another one started, `zest.run.parent_id` (the `zest.run.id` of that run) and `zest.run.parent_call_id` (the `explore` or `build` call it works for). The runs of a [`/review`](review.md) share one `zest.run.parent_id`, the review's own ID, which has no span, and their `zest.run.parent_call_id` is `review-1` for the reviewer and `review-2` and up for the adjudicators; `gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens`, `gen_ai.usage.cache_read.input_tokens` and `gen_ai.usage.cache_creation.input_tokens`, the totals of the run's own `chat` spans, those of failed requests included, counted as those spans count them, so an explore helper's or the builder's tokens are on its own run's span, not its parent's; status error when the run didn't finish, with `error.type` `zest_exited` for a run still open when Zest exits |
| `chat <model>`, one per model request, its retries included (span kind client) | the run | `gen_ai.provider.name` (`anthropic`, `openai`, `gcp.gemini`, `x_ai`, or the name of [a server you added](other-servers.md)), `gen_ai.request.model`, `gen_ai.conversation.id` (the session's ID), `gen_ai.request.stream` (always `true`: Zest streams every request), `gen_ai.request.max_tokens` (the limit sent, which is the model's own when that is lower than `model.max_output_tokens`; absent when Zest sends none, as with your ChatGPT plan), `gen_ai.response.model`, `gen_ai.usage.input_tokens` (cached tokens included), `gen_ai.usage.output_tokens`, `gen_ai.usage.cache_read.input_tokens`, `gen_ai.usage.cache_creation.input_tokens`, `gen_ai.response.finish_reasons` (the provider's stop reason), `gen_ai.response.id` (the ID the provider gave the response, such as `msg_…` or `resp_…`), `gen_ai.response.time_to_first_chunk` (seconds from sending the request that answered, after any retries, to its first streamed event), `gen_ai.usage.reasoning.output_tokens` (when the provider reports any; counted in `gen_ai.usage.output_tokens` too, and Anthropic doesn't report them apart), `server.address` and `server.port` (the host and port of the provider's base URL, also on a failed request), `openai.api.type` (`responses`, only with OpenAI, since Zest speaks its Responses API), `zest.request.purpose` (`turn`, `summary`, `compaction` or `extension`, an extension's `model` side request), `zest.request.cost_usd`, or, when Zest doesn't know the cost, `zest.request.cost_unknown` (`true`) and no amount, as with your ChatGPT plan; `zest.request.price_assumed` (`true`) when the model's price isn't available and the provider's middle model's is counted; `zest.request.usage_estimated` (`true`) when a reply broke off and the tokens are what Zest counted until then; on failure `error.type` (the failure's kind, such as `rate limit` or `overloaded`) and status error. A failed or cancelled request has the usage and cost attributes too when the provider had started to answer |
| `execute_tool <tool>`, one per tool call, including calls refused before they ran | the run | `gen_ai.tool.name`, `gen_ai.tool.call.id`, `gen_ai.tool.type`, `zest.approval.source` (such as `user`, `allowlist` or `autopilot`; empty when no decision was made), `zest.tool.outcome` (`completed`, `failed`, `timed_out`, `cancelled`, `rejected`, `not_run`, `denied` or `outcome_unknown`); `error.type` and status error for any outcome but `completed`. `outcome_unknown` is a call still running when Zest exits. `denied` is a call you, the approval policy or a `permissions.deny` rule refused, and its span covers the wait for the decision; a call whose prompt was cancelled, such as with Ctrl+C, or that no one could approve, or whose decision failed, is `not_run`, as the journal records it, with the approval source `cancelled` or `no-approval-channel` when there was one. A call refused before a decision (`rejected`, such as invalid input, or `not_run`, such as past a limit or after an earlier call stopped the run) gets a span of no length. A call to a tool Zest doesn't have is named `(unknown)`, not by the name the model made up, so metric series stay few. A `build` call's span also carries `zest.build.tasks`, how many tasks the handoff gave, and `zest.build.report`, `complete` or `incomplete` ([the builder's report](builder.md#the-report)); the builder's `build_report` call is a span of its own under the builder's run. |
| `zest.extension <name>`, one per run of an extension: a `command_check` or `edit_check` on a call, an `output_filter` on its result, or the extension's own tool | the call's `execute_tool` span for a filter or a tool; the run for a check, which runs before the call's `execute_tool` span starts | `zest.extension.kind` (`command_check`, `edit_check`, `output_filter` or `tool`), `zest.extension.status` (such as `passed` or `failed`), and `error.type` with the reason, such as `cancelled` or `timed_out`, when it didn't pass |
| `zest.extension.<door>`, one per recorded use of a door ([extensions.md](extensions.md)): `exec`, `http`, `model`, `user`, `files.read` or `files.write` (one per run that used files), `state` (when its folder was full), and `zest.extension.net` per network handle, from its opening to its end. `env`, `clock` and `random` have no record, so no span | the extension's span | `zest.extension.door` (the door as granted, such as `net.listen`), `zest.extension.op` for `net` (`connect`, `listen` or `accept`) and `user` (`show` or `ask`), `zest.extension.grant` (the grant that allowed it, as written in the config; absent when the use was refused before it started, with `denied`, `read_only`, `bad_request`, `limit`, `too_large` or `not_in_describe`, and for `files` when more than one grant of that door exists), `error.type` (the door's error code, such as `denied` or `read_only`) when refused or failed, `network.transport` (`tcp` or `udp`) for `net` and `http`, `zest.extension.net.bytes_sent` and `zest.extension.net.bytes_received` for `net`, `http.request.body.size`, `http.response.body.size` and `http.response.status_code` for `http`, `process.exit.code` for an `exec` command that ran to its end, `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens` for `model`, whose span links to the extension's own `chat` span (`zest.request.purpose` `extension`) |

Metrics:

| Metric | Kind, unit | Attributes |
|---|---|---|
| `gen_ai.client.token.usage` | histogram, `{token}` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.token.type` (`input` or `output`), `gen_ai.request.model`, `gen_ai.response.model`, `server.address`, `server.port` |
| `gen_ai.client.operation.duration` | histogram, `s` | as above without the token type, and `error.type` for a failed request |
| `gen_ai.client.operation.time_to_first_chunk` | histogram, `s` | as `gen_ai.client.token.usage` without the token type; one value per answered request, as its `chat` span's `gen_ai.response.time_to_first_chunk` |
| `zest.model.cost` | counter, `{USD}` | `gen_ai.provider.name` (`anthropic`, `openai`, `gcp.gemini`, `x_ai`, or the name of [a server you added](other-servers.md)), `gen_ai.request.model`, and `zest.request.price_assumed` (`true`) for a cost at an assumed price; the cost as the provider reports it or by its price list, failed requests that used tokens included. A request whose cost is unknown adds nothing, so with your ChatGPT plan there is no such metric |
| `zest.tool.calls` | counter, `{call}` | `gen_ai.tool.name`, `zest.approval.source`, `zest.tool.outcome` |

Metric attributes hold no session, run or call ID. Each Zest process is its own metric source, though: its random `service.instance.id` starts a new set of series every time Zest starts, which a Prometheus-style backend turns into an `instance` label. Where active series cost money, have the collector drop or aggregate away `service.instance.id`.

## No logs or events

Zest sends no OpenTelemetry logs or events: with `include_content = true` the spans hold what an event would. If you sample traces and need every prompt, use [`--trace`](trace.md).

## What is never sent

- **The API key and the ChatGPT sign-in**, in any form, also where a tool call's ID holds one, and no request header Zest sends to the model.
- **The collector's headers**: they go only to the collector as headers, and `zest config show`, the logs, the journal, the trace file and error messages never show their values. Zest keeps `OTEL_EXPORTER_OTLP_HEADERS` and `OTEL_EXPORTER_OTLP_{TRACES,METRICS,LOGS}_HEADERS` out of the environment of every command it runs, as it does the API key.
- **Content**, unless `telemetry.include_content = true`: no prompt, reply, system prompt, command, path, file content or output. Error spans carry the error's kind, never its message, since a message can hold a path.

With `include_content = true`, the chat spans also carry `gen_ai.system_instructions`, `gen_ai.input.messages` and `gen_ai.output.messages`, and the tool spans `gen_ai.tool.call.arguments`, `gen_ai.tool.call.result` and `gen_ai.tool.description`, the description the model was given for that tool, in the conventions' JSON message format. A description counts as content because much of it isn't Zest's own text: a [command tool](command-tools.md)'s comes from your config file, an [MCP](mcp.md) tool's from its server and an [extension](extensions.md)'s from the module, and an MCP description alone can be 8 KiB, on every call's span. A tool result has the API key removed, as the model gets it. An image, in a prompt or a tool's result, is a part of type `image` with its media type and without its data. What only the provider can read, such as encrypted reasoning and the data of a compaction, is left out. Turn it on only for a collector you trust with your code. The door spans then also carry what the extension asked for: `url.full` (without its query string, with granted `env` values hidden), `server.address` and `server.port` (the host and port requested), `network.local.address`, `network.local.port`, `network.peer.address` and `network.peer.port`, `tls.protocol.version`, `process.command_args` and `zest.extension.paths`. Without it they never carry a URL, host, address, argv or path, since an extension chooses those and could fill them with command output.

## When the collector fails

Telemetry never stops or slows a session. Spans wait in a queue of 2048 (`OTEL_BSP_MAX_QUEUE_SIZE`); when it is full, new ones are dropped. Each export gives up after 5 seconds, or what `OTEL_EXPORTER_OTLP_TIMEOUT` sets, and isn't retried; when no answer came, the notice says `nothing answered in time`. The first failure prints one notice, in the session or on stderr with `--print` and `zest acp`, such as:

```text
zest: telemetry: sending telemetry to http://127.0.0.1:4318/v1/traces failed, so some of it is lost; the session goes on: …
```

naming the URL of the signal that failed, traces or metrics, with `through the proxy the environment names` after it when it got no answer through one, and later failures are only written to Zest's log. A collector's redirect isn't followed, since your spans and headers would go to an address you didn't name: it counts as a failure, and the notice says to name the collector's own address as the endpoint. When Zest exits, after `/exit`, Ctrl+C, the end of a `--print` run or the editor closing `zest acp`, it sends what is left, traces and metrics side by side, waiting at most 3 seconds for each, so a collector that hangs on one doesn't cost the other; a failure then says `failed as Zest exited` instead of that the session goes on. A second Ctrl+C, which force-quits, doesn't wait.

## The trace file

Telemetry and [`--trace`](trace.md) are fed by the same records: the trace file is the local, complete record for debugging Zest, and telemetry the summary for your observability tools. Either works without the other.
