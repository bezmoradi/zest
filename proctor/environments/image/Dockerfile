FROM docker.io/library/alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
RUN apk add --no-cache bash util-linux-misc docker-cli tmux git coreutils findutils curl make perl && ln -s /bin/true /usr/bin/true
COPY --chmod=0555 zest zest-jsonl-check zest-mcp-fake zest-acp-client zest-split-proxy zest-tls-echo /usr/local/bin/
COPY wasm/ /usr/local/share/zest-wasm/
RUN chmod 0555 /usr/local/share/zest-wasm && chmod 0444 /usr/local/share/zest-wasm/*
