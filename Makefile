GOLANGCI_LINT_VERSION := v2.15.0
GO_ARCH_LINT_VERSION := v1.19.3
GOVULNCHECK_VERSION := v1.10.0

.PHONY: build run lint comments arch-check tags vuln check proctor proctor-docker

build:
	@go build -o zest ./cmd/zest

run:
	@go run ./cmd/zest

lint: comments
	@go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

comments:
	@git ls-files -co --exclude-standard | go run -C tools/repocheck . comments "$(CURDIR)"

arch-check: tags
	@out="$$(go run github.com/fe3dback/go-arch-lint@$(GO_ARCH_LINT_VERSION) check --output-color=false 2>&1)"; \
	rc=$$?; \
	printf '%s\n' "$$out"; \
	if [ $$rc -ne 0 ]; then exit $$rc; fi; \
	printf '%s\n' "$$out" | grep -Eq '^[[:space:]]*On \| Base: component imports' || { echo 'arch-check: component-imports linter is OFF, refusing to pass'; exit 1; }; \
	printf '%s\n' "$$out" | grep -Eq '^[[:space:]]*On \| Advanced: vendor imports' || { echo 'arch-check: vendor-import lock is OFF, refusing to pass'; exit 1; }

tags:
	@go run -C tools/repocheck . tags "$(CURDIR)/internal/core"

vuln:
	@go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

check:
	@unformatted="$$(gofmt -l . tools)"; if [ -n "$$unformatted" ]; then printf '%s\n' "$$unformatted"; echo 'check: run gofmt -w .'; exit 1; fi
	@go vet ./...
	@go vet -C tools/repocheck ./...
	@$(MAKE) --no-print-directory lint arch-check

proctor: build
	@proctor run --config proctor/proctor.yaml

proctor-docker:
	@proctor run --config proctor-docker/proctor.yaml

.PHONY: eval-setup eval-build eval eval-selftest

eval-setup:
	@[ -n "$(ZEST_EVAL_VENV)" ] || { echo 'eval-setup: set ZEST_EVAL_VENV to a folder outside the repository'; exit 2; }
	@uv venv --python 3.13 "$(ZEST_EVAL_VENV)"
	@uv pip install --python "$(ZEST_EVAL_VENV)/bin/python" --require-hashes --only-binary :all: -r evals/requirements.txt

eval-build:
	@CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o evals/build/zest-linux-amd64 ./cmd/zest
	@CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o evals/build/zest-linux-arm64 ./cmd/zest
	@go build -o evals/build/zest-host ./cmd/zest

eval:
	@[ -n "$$ZEST_EVAL_ANTHROPIC_API_KEY" ] || { echo 'eval: set ZEST_EVAL_ANTHROPIC_API_KEY to the key this eval may spend; no other key or login is read'; exit 2; }
	@evals/run.sh $(EVAL_ARGS)

eval-selftest:
	@evals/selftest/run.sh

.PHONY: eval-oracle

eval-oracle:
	@evals/run.sh --oracle $(EVAL_ARGS)
