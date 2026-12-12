GOLANGCI_LINT_VERSION := v2.15.0
GO_ARCH_LINT_VERSION := v1.19.3
GOVULNCHECK_VERSION := v1.10.0
ACTIONLINT_IMAGE := docker.io/rhysd/actionlint:1.7.12@sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667
ZIZMOR_IMAGE := ghcr.io/zizmorcore/zizmor:1.32.0@sha256:3014cc8f68f663935f69b3c3e0e41f5ce102b268d97db13db0f62208747f860d
SHELLCHECK_IMAGE := docker.io/koalaman/shellcheck:v0.11.0@sha256:61862eba1fcf09a484ebcc6feea46f1782532571a34ed51fedf90dd25f925a8d
LYCHEE_IMAGE := docker.io/lycheeverse/lychee:0.24.2@sha256:e2d19e57cf6ab037026f20b8e449a1f30d9d7f81eef4194763aab2eab20bd28d
GITLEAKS_IMAGE := ghcr.io/gitleaks/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f
MARKDOWNLINT_IMAGE := docker.io/davidanson/markdownlint-cli2:v0.24.2@sha256:c768e94d8bb161c449bde28f60656929ca1f02c3010a405f65c9cac71563a889
TYPOS_VERSION := 1.53.0
INSTRUCTIONS_MAX_BYTES := 3700
GO_MODULES := . tools/repocheck proctor/tools/jsonlcheck proctor/tools/mcpfake proctor/tools/acpclient proctor/tools/splitproxy
CROSS_TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

.PHONY: build run lint comments arch-check tags pins changelog instructions fix fix-check tidy-check vuln check cross-build files workflows shell markdown spelling links secrets audit proctor proctor-docker

build:
	@go build -o zest ./cmd/zest

run:
	@go run ./cmd/zest

lint: comments
	@for m in $(GO_MODULES); do (cd "$$m" && GOWORK=off go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run --config "$(CURDIR)/.golangci.yml" ./...) || { echo "lint: golangci-lint failed in $$m"; exit 1; }; done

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

pins:
	@go run -C tools/repocheck . pins "$(CURDIR)"

changelog:
	@go run -C tools/repocheck . changelog "$(CURDIR)"

instructions:
	@go run -C tools/repocheck . instructions "$(CURDIR)" $(INSTRUCTIONS_MAX_BYTES)

fix:
	@for m in $(GO_MODULES); do (cd "$$m" && GOWORK=off go fix ./...) || exit 1; done

fix-check:
	@for m in $(GO_MODULES); do (cd "$$m" && GOWORK=off go fix -diff ./...) || { echo "fix-check: go fix would change $$m; run make fix"; exit 1; }; done

tidy-check:
	@for m in $(GO_MODULES); do (cd "$$m" && GOWORK=off go mod tidy -diff) || { echo "tidy-check: go.mod or go.sum in $$m isn't tidy; run go mod tidy there"; exit 1; }; done

vuln:
	@go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	@cd tools/repocheck && GOWORK=off go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	@cd proctor/tools/jsonlcheck && GOWORK=off go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	@cd proctor/tools/mcpfake && GOWORK=off go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	@cd proctor/tools/acpclient && GOWORK=off go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	@cd proctor/tools/splitproxy && GOWORK=off go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

check:
	@unformatted="$$(git ls-files -co --exclude-standard -z '*.go' | xargs -0 gofmt -l)"; if [ -n "$$unformatted" ]; then printf '%s\n' "$$unformatted"; echo 'check: run gofmt -w .'; exit 1; fi
	@go vet ./...
	@go vet -C tools/repocheck ./...
	@go vet -C proctor/tools/jsonlcheck ./...
	@go vet -C proctor/tools/mcpfake ./...
	@go vet -C proctor/tools/acpclient ./...
	@go vet -C proctor/tools/splitproxy ./...
	@$(MAKE) --no-print-directory lint arch-check pins fix-check tidy-check changelog instructions

cross-build:
	@for t in $(CROSS_TARGETS); do \
		echo "cross-build: $$t"; \
		GOOS=$${t%/*} GOARCH=$${t#*/} CGO_ENABLED=0 go build ./... && \
		GOOS=$${t%/*} GOARCH=$${t#*/} CGO_ENABLED=0 go vet ./... || exit 1; \
	done

files:
	@sh scripts/check-files.sh

workflows:
	@docker run --rm --network none -v "$(CURDIR):/repo:ro" -w /repo $(ACTIONLINT_IMAGE)
	@if [ -n "$$GH_TOKEN" ]; then net=bridge; offline=; else net=none; offline=--offline; fi; \
	docker run --rm --network "$$net" -e GH_TOKEN -v "$(CURDIR):/repo:ro" -w /repo $(ZIZMOR_IMAGE) --strict-collection --no-progress --color never $$offline .github

shell:
	@git ls-files -z '*.sh' | xargs -0 docker run --rm --network none -v "$(CURDIR):/mnt:ro" -w /mnt $(SHELLCHECK_IMAGE) -S warning

markdown:
	@git ls-files -z '*.md' ':!:evals/*/tasks/*/instruction.md' | xargs -0 docker run --rm --network none -v "$(CURDIR):/workdir:ro" -w /workdir $(MARKDOWNLINT_IMAGE)

spelling:
	@command -v typos >/dev/null || { echo "spelling: typos isn't installed; install typos $(TYPOS_VERSION) from https://github.com/crate-ci/typos/releases"; exit 1; }
	@typos --version | grep -qx 'typos-cli $(TYPOS_VERSION)' || { echo "spelling: this is $$(typos --version), but the pin is typos $(TYPOS_VERSION), which CI runs"; exit 1; }
	@git ls-files -z | xargs -0 typos --config .typos.toml --format brief

links:
	@git ls-files -z '*.md' | xargs -0 docker run --rm --network none -v "$(CURDIR):/input:ro" -w /input $(LYCHEE_IMAGE) --offline --include-fragments --no-progress

secrets:
	@common=$$(cd "$$(git rev-parse --git-common-dir)" && pwd -P) && \
	docker run --rm --network none -v "$(CURDIR):/repo:ro" -v "$$common:$$common:ro" -w /repo $(GITLEAKS_IMAGE) git --config .gitleaks.toml --log-opts="--full-history HEAD" --redact --verbose --no-banner --no-color .
	@tree=$$(mktemp -d) && trap 'rm -rf "$$tree"' EXIT && \
	git ls-files -co --exclude-standard -z | xargs -0 sh -c 'for f; do [ -e "$$f" ] && printf "%s\0" "$$f"; done; true' sh | tar --null -T - -cf - | tar -xf - -C "$$tree" && \
	docker run --rm --network none -v "$(CURDIR)/.gitleaks.toml:/gitleaks.toml:ro" -v "$$tree:/tree:ro" $(GITLEAKS_IMAGE) dir --config /gitleaks.toml --redact --verbose --no-banner --no-color /tree

audit: files workflows shell markdown spelling links secrets

proctor: build
	@proctor run --config proctor/proctor.yaml --instances 4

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
