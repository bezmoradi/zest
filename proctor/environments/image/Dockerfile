FROM docker.io/library/alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
RUN apk add --no-cache bash util-linux-misc docker-cli tmux git curl make perl && ln -s /bin/true /usr/bin/true
COPY --chmod=0555 zest zest-jsonl-check zest-mcp-fake zest-acp-client zest-split-proxy zest-tls-echo /usr/local/bin/
COPY wasm/ /usr/local/share/zest-wasm/
RUN chmod 0555 /usr/local/share/zest-wasm && chmod 0444 /usr/local/share/zest-wasm/*
