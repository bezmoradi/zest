# Developing Zest

## Setup

- Go at the version in `go.mod` (1.27.5). With `GOTOOLCHAIN=auto`, an older Go downloads it on first build.
- git, and for the specs, Proctor 0.15 (`proctor version`) and Docker.

```text
make build        build ./zest
make check        everything CI checks except govulncheck and the specs
make vuln         govulncheck
make proctor      build, then run the Proctor specs on this machine
```

## Why the build is set up this way

These reasons used to live in comments, which the project doesn't allow.

- **Linters run through `go run <module>@<version>`**, pinned in the Makefile, so they never enter `go.mod`. The first run compiles them, which is slow once. Raise the golangci-lint pin with each Go minor release: a golangci-lint older than the toolchain fails with "export data version … is greater than maximum supported version".
- **`make arch-check` refuses to pass when a linter is off.** go-arch-lint exits 0 with its component-import check or vendor-import lock switched off, so the Makefile also checks that both banner lines say `On`.
- **`allow.depOnAnyVendor: false`** gives the core no third-party access, so a vendor import in the core fails; vendors are granted per component with `anyVendorDeps`.
- **`allow.deepScan: false`**: deep scan follows dependency injection and reports the composition root's wiring as an adapter-to-service edge that doesn't exist in the import graph.
- **The comment check** (`tools/repocheck comments`) reads Go files with Go's own scanner, so `//` inside a string isn't a comment. For YAML and TOML it treats `#` after whitespace and outside quotes as a comment; for the Makefile, shell scripts, `.gitignore` and Dockerfiles, `#` after whitespace or at the start of a line, apart from a `#!` first line. `go.mod` is skipped, because Go writes `// indirect` itself.
- **The tag check** (`tools/repocheck tags`) fails on any struct tag under `internal/core`, not only `json`, because the core has no reason for tags at all.
- **CI checks out with `persist-credentials: false`**, so the token isn't left in `.git/config` for later steps, and its workflow token is read-only.
- **`setup-go` reads `go-version-file: go.mod` with `check-latest: true`**, so CI builds with exactly the version in `go.mod`, which is raised with each Go security patch.

## Pinned versions

| Tool | Version | Where |
|---|---|---|
| golangci-lint | v2.15.0 | `Makefile` |
| go-arch-lint | v1.19.3 | `Makefile` |
| govulncheck | v1.10.0 | `Makefile` |
| Proctor | 0.15 | `proctor/proctor.yaml`, `.github/workflows/proctor.yml` |

Workflow actions are pinned by commit SHA:

| Action | SHA | Version |
|---|---|---|
| `actions/checkout` | `3d3c42e5aac5ba805825da76410c181273ba90b1` | v7.0.1 |
| `actions/setup-go` | `d8cbb8045d7f43706b9177cceb36c1f91a6644d5` | v7.1.0 |
| `actions/upload-artifact` | `cf430e030ddbb5b0abf93d22962f4752f3646cd9` | v7.0.2 |
| `actions/download-artifact` | `9000827ccba6bdab643e8b6fd33ac0654aef8333` | v8.0.2 |
| `bezmoradi/proctor/actions/setup-proctor` | `a5a6e051a477c5affd93fedb296d3d02114267a7` | v0.15.0 (the commit the `v0.15.0` tag points to) |

Update a SHA and its row here together.

Container images are pinned by digest:

| Image | Digest | Where |
|---|---|---|
| `alpine:3.25` | `sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc` | `proctor/environments/image/Dockerfile` (the test image; `util-linux-misc` gives `script`) |
| `gcr.io/distroless/static-debian12:nonroot` | `sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab` | `proctor/environments/compose.yaml` (the simulator) |

## Running the specs

`make proctor` builds Zest and runs the specs on this machine, with the simulator on loopback over http. `ZEST_PROCTOR_TOPOLOGY=container proctor run` runs them the way CI does: Zest in a long-lived container of the test image, the simulator over https with its own CA, which Zest trusts through `SSL_CERT_FILE`. In CI, the workflow builds the image once, passes it to the verify job by digest, and runs `proctor run --authoritative`; the environment scripts then refuse to build anything, so the tested commit's code never builds on the verify host.

Proctor can't check JSON Lines against a schema, so `proctor/tools/jsonlcheck` (its own Go module) wraps `zest --output jsonl`, validates every line against `proctor/schemas/jsonl-v1.strict.schema.json`, and prints one JSON summary for the specs to assert on. The test image has bash (the bash tool needs it) and util-linux `script`, and the zest container sits on an internal Docker network, so Zest under test can reach the simulator but not the internet. Run the specs from a shell without a controlling terminal (CI has none): the no-`--yes` specs expect no approval channel, and a terminal would let Zest prompt on it. The suite takes about seven minutes, because two specs wait out the 120 s command timeout and the 90 s stream-silence limit.

Authoritative runs need CODEOWNERS on the base branch (`.github/CODEOWNERS`), a `review-override` label, and branch protection requiring the `Proctor verdict` check.
