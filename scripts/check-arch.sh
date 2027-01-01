#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
go_arch_lint_version=v1.19.3
root=$(pwd)
failed=
export GOWORK=off

note() {
	echo "check-arch: $1"
	failed=1
}

report=$(go run "github.com/fe3dback/go-arch-lint@$go_arch_lint_version" check --output-color=false 2>&1) || note "go-arch-lint found an import .go-arch-lint.yml doesn't allow, or couldn't run"
printf '%s\n' "$report"
for linter in 'Base: component imports' 'Advanced: vendor imports'; do
	printf '%s\n' "$report" | grep -Eq "^[[:space:]]*On \| $linter" || note "go-arch-lint's linter '$linter' is off, so its silence proves nothing"
done
go run -C tools/repocheck . tags "$root/internal/core" || note "the core holds a struct tag or a wire format's import"
go run -C tools/repocheck . items "$root" || note "an item on the screen reaches past the contract, is named outside the layout, or carries what JSON drops"
go run -C tools/repocheck . wasm "$root/internal/adapters/extensions" || note "a WebAssembly gate is missing or open"

[ -z "$failed" ] || exit 1
echo "check-arch: the import rules, the core's tags, the items on the screen and the WebAssembly gates hold"
