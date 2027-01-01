FROM docker.io/library/alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
RUN apk add --no-cache bash util-linux-misc docker-cli tmux git curl jq make perl && ln -s /bin/true /usr/bin/true && ln -s /bin/false /usr/bin/false
COPY --chmod=0555 bin/ /usr/local/bin/
COPY wasm/ /usr/local/share/zest-wasm/
