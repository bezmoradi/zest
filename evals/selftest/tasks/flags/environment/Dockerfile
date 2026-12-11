FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get update && apt-get install -y --no-install-recommends git && rm -rf /var/lib/apt/lists/*
WORKDIR /app
RUN git init -q . && git -c user.name=selftest -c user.email=selftest@example.invalid commit -q --allow-empty -m base && git -c user.name=selftest -c user.email=selftest@example.invalid commit -q --allow-empty -m fix && git checkout -q --detach HEAD~1
