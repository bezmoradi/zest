.PHONY: build run fix proctor proctor-container proctor-macos proctor-docker discover-undo

build:
	@go build -tags grpcnotrace -ldflags "-X main.stamp=$$(git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null)" -o zest ./cmd/zest

run:
	@go run -tags grpcnotrace -ldflags "-X main.stamp=$$(git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null)" ./cmd/zest

fix:
	@hosts=$$(sh scripts/go-modules.sh host) && for m in $$hosts; do (cd "$$m" && GOWORK=off go fix ./...) || exit 1; done
	@guests=$$(sh scripts/go-modules.sh wasm) && for m in $$guests; do (cd "$$m" && GOWORK=off GOOS=wasip1 GOARCH=wasm go fix ./...) || exit 1; done

proctor:
	@proctor run --config proctor/main/proctor.yaml --instances 4 $(PROCTOR_FLAGS)

proctor-container:
	@ZEST_PROCTOR_TOPOLOGY=container proctor run --config proctor/main/proctor.yaml --instances 4 $(PROCTOR_FLAGS)

proctor-macos:
	@proctor run --config proctor/macos/proctor.yaml

proctor-docker:
	@proctor run --config proctor/docker/proctor.yaml

discover-undo:
	@proctor discover --config proctor/undo/proctor.yaml $(PROCTOR_FLAGS)
