# Development

This page is for working on Zest itself. [CLAUDE.md](../CLAUDE.md) holds the rules every change follows, for people and coding agents alike.

## Setup

- Go at the version in `go.mod` (1.27.5). With `GOTOOLCHAIN=auto`, an older Go downloads it on first build.
- git, and for the specs, a Proctor 0.22 release (`proctor version`) and Docker.
- For `make audit`, Docker and [typos](https://github.com/crate-ci/typos/releases) 1.53.0 on your `PATH`; `make spelling` refuses another version, so it agrees with CI.

```text
make build        build ./zest
make check        gofmt, go vet, golangci-lint, the comment, tag, architecture and pin checks, go fix, go mod tidy, the changelog and the instruction files
make cross-build  build and vet for every release target (linux and darwin, amd64 and arm64)
make vuln         govulncheck on every Go module
make audit        file hygiene, workflow lint, shellcheck, Markdown style, spelling, offline links and the secret scan; needs Docker and typos
make fix          apply go fix to every Go module
make proctor      build, then run the main Proctor suite on this machine
make proctor-docker  run the Docker suite in containers
```

## Why the build is set up this way

These reasons used to live in comments, which the project doesn't allow.

- **Linters run through `go run <module>@<version>`**, pinned in the Makefile, so they never enter `go.mod`. `make lint` runs golangci-lint in every module of `GO_MODULES`, each with `GOWORK=off` and the root `.golangci.yml`. The first run compiles them, which is slow once. Raise the golangci-lint pin with each Go minor release: a golangci-lint older than the toolchain fails with "export data version … is greater than maximum supported version".
- **errcheck also checks blank assignments and type assertions** (`check-blank`, `check-type-assertions` in `.golangci.yml`), so `_ = f.Close()` or `_, _ = fmt.Fprintln(stderr, ...)` fails `make lint`: every error is returned, joined with the error that caused the cleanup, or matched against the one error that is expected, such as a file that is already gone. `errors.AsType` is the one exclusion, since its first result is the matched error, not a failure, and a check that needs only the yes or no discards it. errcheck's default exclusions stay, so a bare `fmt.Fprintf(&b, ...)` into a `strings.Builder`, which can't fail, passes, and so does a bare `fmt.Fprintf` to a real writer: write those through a helper that returns the error, such as `printNotice`.
- **`make arch-check` refuses to pass when a linter is off.** go-arch-lint exits 0 with its component-import check or vendor-import lock switched off, so the Makefile also checks that both banner lines say `On`.
- **`allow.depOnAnyVendor: false`** gives the core no third-party access, so a vendor import in the core fails; vendors are granted per component with `anyVendorDeps`.
- **Git worktrees live in `.claude/worktrees/`**, which `.gitignore` lists, so a second checkout for a parallel change or a run against an older commit stays inside the repository. Each one is a full copy of the repository, so no check may walk the folder tree on its own: the format check takes its file list from `git ls-files` like the other checks, and `.go-arch-lint.yml` excludes `.claude/worktrees`. Go's `./...` already skips it, since its name starts with a dot.
- **`allow.deepScan: false`**: deep scan follows dependency injection and reports the composition root's wiring as an adapter-to-service edge that doesn't exist in the import graph.
- **The comment check** (`tools/repocheck comments`) reads Go files with Go's own scanner, so `//` inside a string isn't a comment. In Python, awk and TOML any `#` outside a string is a comment, and in git's config files (`.gitmodules`, `.lfsconfig`) any `#` or `;` outside a string; in YAML, `#` after whitespace and outside quotes. A backslash escapes a quote inside a double-quoted string, and in Python inside a single-quoted one too; YAML's and TOML's single-quoted strings have no escapes. awk has no single-quoted strings, and a `#` in an awk regular expression such as `/#/` is reported: match `"#"` instead. A Python line that opens a triple-quoted string is a docstring; one that closes a string opened on an earlier line isn't. For the Makefile, shell scripts, Dockerfiles, `.gitignore`, `.dockerignore`, `CODEOWNERS`, `.gitattributes` and `requirements*.txt`, `#` after whitespace or at the start of a line counts, quoted or not. A `#!` first line is never a comment. In Markdown the check reports the start of an HTML comment outside code spans and fenced code blocks. JSON, `go.mod`, `go.sum`, `.gz` archives, `LICENSE` and `SHA256SUMS` are listed as formats that can't carry comments; `go.mod` is on that list because Go writes `// indirect` itself. Any other path fails the check, named, until its type is added to one of the lists in `commentCheck`. The check also reads untracked files git doesn't ignore, so a scratch file of a new type in the checkout fails `make check` too. The markdownlint config is YAML, not JSONC, so the check can read it.
- **The tag check** (`tools/repocheck tags`) fails on any struct tag under `internal/core`, not only `json`, because the core has no reason for tags at all, and on an import of `encoding/json` (v1, v2 or `jsontext`), `encoding/xml`, `encoding/gob` or `reflect` there: decoding a wire format, the model's tool input included, is an adapter's work, and the one decoder that once moved into the core read `json` tags through `reflect`.
- **CI checks out with `persist-credentials: false`**, so the token isn't left in `.git/config` for later steps, and its workflow token is read-only.
- **CI's `verify` job runs every gate** in this order: `make check`, `make cross-build`, `make vuln`, `make audit`, then a step that fails if any of them changed or added a file in the checkout. It runs on every pull request, every push to `main`, every Monday (so new advisories and lint rules reach code nobody touched) and by hand. All its steps are in one job, so the `main` ruleset's required `verify` check covers them.
- **`make cross-build`** builds and vets for each release target, so code that compiles only on the developer's platform, such as `golang.org/x/sys` calls in the shell, journal and prompter adapters, fails in CI and not at release.
- **`make vuln`** checks every Go module: Zest, `tools/repocheck`, `proctor/tools/jsonlcheck`, `proctor/tools/mcpfake`, `proctor/tools/acpclient` and `proctor/tools/splitproxy`, each with `GOWORK=off`.
- **`make fix-check`** (part of `make check`) runs `go fix -diff` on every Go module and fails when it would change anything, so code keeps up with the modernizations each Go release adds. `make fix` applies them.
- **`make tidy-check`** (part of `make check`) runs `go mod tidy -diff` on every Go module and fails when `go.mod` or `go.sum` would change, so a module imported directly is never left marked `// indirect` and nothing unused stays listed.
- **`make changelog`** (part of `make check`, `tools/repocheck changelog`) reads `CHANGELOG.md` and fails unless its first line is `# Changelog`, every section is `## Unreleased` (only at the top) or `## X.Y.Z (YYYY-MM-DD)` with a real date and at least one entry (a line starting with a dash and a space), no version appears twice, `**Breaking:**` only starts an entry, and the newest release is the `VERSION` in `cmd/zest/version.go`. The release notes are built from that file, so a release can't ship without its entries.
- **`make instructions`** (part of `make check`, `tools/repocheck instructions`) keeps the instructions a coding agent loads at every start small: `CLAUDE.md` must stay within `INSTRUCTIONS_MAX_BYTES` in the `Makefile`, set a little above its size so growth is a decision; it must link every file in `.claude/rules/` and each link must resolve; each rule file must have a `paths:` list of double-quoted globs that each match a file, or Claude Code would load it at every start or never; and there's no `AGENTS.md` to split the rules. Raise the budget only after moving what can be scoped to a rule file or a folder's own `CLAUDE.md`.
- **`make audit`** runs each tool from an image pinned by digest, with no network, apart from zizmor, which gets a read-only token in CI to look up action advisories and runs offline without `GH_TOKEN`, and typos, a single binary CI downloads and checks against its SHA-256:
  - `scripts/check-files.sh`: no file over 512 KiB, no CRLF line endings, no merge-conflict markers, no two paths differing only by case, and no Go test file or `testdata` folder;
  - actionlint and zizmor on `.github/`;
  - shellcheck (warnings and errors) on every tracked `*.sh`;
  - markdownlint-cli2 with `.markdownlint-cli2.yaml` on every tracked `*.md`, except the eval tasks' `instruction.md` files, which are prompts sent to the model, not documents, and start without a heading on purpose;
  - typos with `.typos.toml` on every tracked file. The config ignores Zest's own spec IDs (`ba-01`, `ba01` and the like), the deliberately broken `tou\\ch` in the allowlist specs, and the proxy name `gost`; add a real word there, never a misspelling;
  - lychee, offline, on every tracked `*.md`, checking that each relative link and `#anchor` resolves;
  - gitleaks with `.gitleaks.toml`, twice: on the whole history, also from a git worktree (the shared `.git` folder is mounted at its own path), and on the tracked and untracked files of the working tree that git doesn't ignore, so a secret is caught before it is committed. A finding names its rule and file, with the secret redacted. The config adds a rule for Claude OAuth tokens and allows only the specs' dummy key, `proctor-dummy-key-not-a-secret`.
- **CODEOWNERS covers the gates themselves**: `Makefile`, `.golangci.yml`, `.go-arch-lint.yml`, `.gitleaks.toml`, `.typos.toml`, `.markdownlint-cli2.yaml`, `tools/` and `scripts/`, as well as `proctor/`, `proctor-docker/` and `.github/`, so a change that weakens a gate needs the owner's review.
- **The workflow guard** (`.github/workflows/workflow-guard.yml`, a required check) fails a pull request that changes `.github/`, `scripts/`, `tools/`, either Proctor suite, the `Makefile`, a linter config (`.golangci.yml`, `.go-arch-lint.yml`, `.typos.toml`, `.markdownlint-cli2.yaml`) or `.gitleaks.toml`, until the owner adds the `review-override` label after the latest push. It runs on `pull_request_target`, so it always runs `main`'s copy of itself, reads only the pull request's file list and labels through the API, and never checks out the pull request's code; `.github/zizmor.yml` tells zizmor that this trigger is intended for this one file. A pull request that adds the guard isn't checked by it, since `main` doesn't have it yet, and one that changes `GUARDED` is checked against `main`'s list. GitHub blocks `pull_request_target` on public repositories unless an Actions policy allows it, so the repository has one (Settings, Actions, Policies), named "Workflow guard may run on pull_request_target": active, allowing only the `pull_request_target` event, and only for `.github/workflows/workflow-guard.yml`. Without it the guard ends in `startup_failure` and never reports, which blocks every pull request.
- **Every pull request links an issue and says whether it breaks users.** `.github/workflows/pull-requests.yml` runs two required checks on the pull request's own copy: `Linked issue` fails until the description closes an issue (`Closes #<number>`), and `Breaking label` fails until the pull request has exactly one of the labels `breaking` and `not-breaking`. A change is breaking when users must act after it: a flag, config key, exit code, the JSON Lines output or the journal format they rely on changes. Dependabot's pull requests need no issue and count as not-breaking unless labelled `breaking`. Both checks run again when the description or the labels change.
- **Proctor protects `proctor-docker/` as well** (`protected_paths` in `proctor/proctor.yaml`), so a change to the Docker suite is a protected change in `proctor diff` and needs the owner's approval in the `Proctor approval` job, like a change to `proctor/`.
- **`make pins`** (part of `make check`) fails when an action SHA, a SHA-256 in a workflow (such as the typos download in `ci.yml`), a `*_VERSION` or image digest in the `Makefile`, or a digest in the test image's Dockerfile, the simulators' Compose file or `configs/configs.go` isn't listed in this page. A bump that forgets this page fails CI.
- **Dependabot** (`.github/dependabot.yml`) opens one grouped pull request a week for each of: the workflow actions, the three Go modules (Zest, `tools/repocheck`, `proctor/tools/jsonlcheck`) and the test image's base image, each waiting 7 days after a release. It doesn't bump the `go run …@version` pins or the images in the `Makefile`. Each of its pull requests needs this page updated (`make pins` fails until it is) and, when it touches a guarded path, the owner's label.
- **The rulesets are saved** in `.github/rulesets/` (`main.json`, `tags.json`), in the shape GitHub's rulesets API returns them. GitHub doesn't read these files: they record the live settings for review, and a change to either is made in both places.
- **`setup-go` reads `go-version-file: go.mod` with `check-latest: true`**, so CI builds with exactly the version in `go.mod`, which is raised with each Go security patch.

## Pinned versions

| Tool | Version | Where |
|---|---|---|
| golangci-lint | v2.15.0 | `Makefile` |
| go-arch-lint | v1.19.3 | `Makefile` |
| govulncheck | v1.10.0 | `Makefile` |
| actionlint | 1.7.12 | `Makefile` (image below) |
| zizmor | 1.32.0 | `Makefile` (image below) |
| shellcheck | v0.11.0 | `Makefile` (image below) |
| lychee | 0.24.2 | `Makefile` (image below) |
| gitleaks | v8.30.1 | `Makefile` (image below) |
| markdownlint-cli2 | v0.24.2 | `Makefile` (image below) |
| typos | 1.53.0 | `Makefile` (`TYPOS_VERSION`) and `.github/workflows/ci.yml`, whose download for `x86_64-unknown-linux-musl` has SHA-256 `e9f7ad767336661a22b4977e929bdb8fef3d3d1ddb630e0cace651058e762681` |
| Proctor | 0.22 (`requires.proctor` in both suites; CI installs the newest 0.22 release) | `proctor/proctor.yaml`, `proctor-docker/proctor.yaml`, `.github/workflows/proctor.yml` |

Workflow actions are pinned by commit SHA:

| Action | SHA | Version |
|---|---|---|
| `actions/checkout` | `3d3c42e5aac5ba805825da76410c181273ba90b1` | v7.0.1 |
| `actions/setup-go` | `d8cbb8045d7f43706b9177cceb36c1f91a6644d5` | v7.1.0 |
| `actions/upload-artifact` | `cf430e030ddbb5b0abf93d22962f4752f3646cd9` | v7.0.2 |
| `actions/download-artifact` | `9000827ccba6bdab643e8b6fd33ac0654aef8333` | v8.0.2 |
| `bezmoradi/proctor/actions/setup-proctor` | `04afc9f21ca41a309cf5d33cd7f053d1df6138c6` | v0.22.0 (the commit the `v0.22.0` tag points to) |
| `actions/attest` | `1e69f48acb82d1966a394da916b4c1698aa569d6` | v4.2.2 (release workflow only) |

Update a SHA and its row here together.

The Docker suite's VM downloads are pinned by SHA-256 in `.github/workflows/proctor.yml`:

| Download | SHA-256 |
|---|---|
| Ubuntu 24.04 cloud image, `release-20261017` (`VM_IMAGE_URL`) | `04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94` |
| Docker 28.5.2 static binaries for `x86_64` (`VM_DOCKER_VERSION`) | `ea90cfd12e1eeb12aa1c971741adb8bd4ed88e2a574eaac13f5029a1dbc6300d` |

Container images are pinned by digest:

| Image | Digest | Where |
|---|---|---|
| `alpine:3.25` | `sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc` | `proctor/environments/image/Dockerfile` (the test image; `util-linux-misc` gives `script`) |
| `gcr.io/distroless/static-debian12:nonroot` | `sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab` | `proctor/environments/compose.yaml` (the simulator) |
| `docker.io/rhysd/actionlint:1.7.12` | `sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667` | `Makefile` (`make workflows`) |
| `ghcr.io/zizmorcore/zizmor:1.32.0` | `sha256:3014cc8f68f663935f69b3c3e0e41f5ce102b268d97db13db0f62208747f860d` | `Makefile` (`make workflows`) |
| `docker.io/koalaman/shellcheck:v0.11.0` | `sha256:61862eba1fcf09a484ebcc6feea46f1782532571a34ed51fedf90dd25f925a8d` | `Makefile` (`make shell`) |
| `docker.io/lycheeverse/lychee:0.24.2` | `sha256:e2d19e57cf6ab037026f20b8e449a1f30d9d7f81eef4194763aab2eab20bd28d` | `Makefile` (`make links`) |
| `ghcr.io/gitleaks/gitleaks:v8.30.1` | `sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f` | `Makefile` (`make secrets`) |
| `docker.io/davidanson/markdownlint-cli2:v0.24.2` | `sha256:c768e94d8bb161c449bde28f60656929ca1f02c3010a405f65c9cac71563a889` | `Makefile` (`make markdown`) |
| `docker.io/library/buildpack-deps:trixie` | `sha256:53cc146418fe93a530d1e2dc2deac5ed5b075e3612d5e17ab3b5f6bfaade48fb` | `configs/configs.go` (`DefaultIsolateImage`, the default `--isolate` image every user gets; a multi-platform index with `linux/amd64` and `linux/arm64`, checked 2026-12-16) |

## Running the specs

Zest has two Proctor suites:

- **The main suite** (`proctor/`) holds every spec except the isolation family. `make proctor` builds Zest and runs it on this machine, with the simulator on loopback over http. `ZEST_PROCTOR_TOPOLOGY=container proctor run --config proctor/proctor.yaml` runs it the way CI does: Zest in a long-lived container of the test image, the simulator over https with its own CA, which Zest trusts through `SSL_CERT_FILE`. In CI, the workflow builds the image once, passes it to the verify job by digest, and runs `proctor run --authoritative`; the environment scripts then refuse to build anything, so the tested commit's code never builds on the verify host. Both simulators speak https there, each with its own CA, since Zest refuses plain http to a release source that isn't loopback. This run is the `Proctor verdict` check.
- **The Docker suite** (`proctor-docker/`) holds the isolation specs (`isolation`, `isolation-hardening`), which need Docker, so its zest container gets the daemon's socket (`/var/run/docker.sock`, added by `proctor/environments/compose.docker.yaml`) and the test image has the Docker CLI. `make proctor-docker` runs it locally in the container topology. Its environment scripts set `ZEST_DOCKER_SOCKET=1` and run the main suite's scripts, so both suites start the same containers; only this suite's zest container can reach Docker.

Why two suites: whoever controls Docker is root on the machine Docker runs on, so a program that can reach a Docker socket could rewrite the files and simulators Proctor reads its results from. Proctor therefore refuses an authoritative run whose cli container mounts a Docker socket (MODE-06), and an authoritative run runs every listed spec. The main suite stays authoritative and tamper-proof; the Docker suite runs in its own CI job, `Proctor Docker suite (VM, not authoritative)`, which is a required check but not part of the verdict: it shows the isolation specs pass, not that the pull request's code couldn't change the result.

That job keeps Docker away from the runner: it boots a throwaway VM on the runner (QEMU with KVM, an Ubuntu cloud image and a static Docker, each pinned by SHA-256 in `.github/workflows/proctor.yml`), and every container of the run, the zest container and the simulators included, runs in the VM's Docker. The job has only read access to the repository and no token that can write.

- The VM has no network of its own (QEMU's `restrict=on`); only its SSH port and the two simulator ports are forwarded from the runner. The images it needs are pulled on the runner before any of the tested commit's code runs and loaded into it, the simulators' base image under a local tag, since `docker load` drops the digest a pinned reference looks for.
- One folder, `$RUNNER_TEMP/vm-share`, is shared with the VM over 9p at the same path, and never Proctor's own `TMPDIR`, which holds the environment scripts Proctor runs. `ci-up.sh` puts the instance's files there when `ZEST_VM_SHARE` is set, and links the instance's folder to it inside the VM, so `${instance.dir}` paths and the bind mounts Zest asks for under `--isolate` resolve in the VM to the same files the runner reads. The fs driver never follows a symbolic link, so a link written into the share can't make Proctor read the runner's files.
- A step before and after the run checks that the runner's own Docker runs no container and holds no test image.

The macOS job runs the main suite on loopback; macOS runners have no Docker. On a Mac, `make proctor-docker` runs the Docker suite with Docker Desktop, whose file sharing shows a folder a container set to `0311` as `0711`, so `ish-10` fails there; it passes where the modes are real.

The MCP specs (`proctor/specs/mcp.yaml` and `mcp-fingerprint.yaml`) need MCP servers whose misbehavior they control, so `proctor/tools/mcpfake` (its own Go module, standard library only, built by `prepare.sh` as `zest-mcp-fake`) serves MCP over stdio and streamable HTTP, with an OAuth flow (dynamic registration or a pre-registered client, PKCE, refresh) and tools that echo, wait, fail, answer hugely or break the protocol; its stdio side's `--tool FILE` reads one tool's definition from a file at each `tools/list` and sends it byte for byte, so a spec can change a tool between runs; its `browse` mode stands in for the browser through `$BROWSER`. It is written by hand, not with the MCP SDK, so it can break the protocol on purpose. The ACP specs (`proctor/specs/acp.yaml`) need an editor, so `proctor/tools/acpclient` (its own Go module, standard library only, built as `zest-acp-client`) starts `zest` with the arguments it gets, plays a JSON script the spec writes (messages to send, raw lines, waits for a matching message, answers to permission requests, closing stdin, a signal), answers a permission request Zest withdraws with `$/cancel_request` as an editor should, and prints one JSON value with every message it received, the lines that weren't JSON, the messages each named wait matched, Zest's exit code and its stderr. It knows nothing of ACP beyond JSON-RPC framing and the permission answer, so the specs, not the client, say what Zest must do. Proctor can't check JSON Lines against a schema, so `proctor/tools/jsonlcheck` (its own Go module) wraps `zest --output jsonl`, validates every line against `proctor/schemas/jsonl-v1.strict.schema.json`, and prints one JSON summary for the specs to assert on. Proctor's simulator sends each stream event whole, so `proctor/specs/sse-split.yaml` runs Zest through `proctor/tools/splitproxy` (its own Go module, standard library only, built as `zest-split-proxy`): it listens on a loopback port, starts `zest` with `ANTHROPIC_BASE_URL` pointing at itself, forwards each request to the real `ANTHROPIC_BASE_URL` without any proxy and trusting the system's certificates, which on Linux include the file `SSL_CERT_FILE` names, and hands every response body to Zest in writes of 1, 2, 3 and so on up to 7 bytes, then 1 again, flushing after each; a body the simulator cut is cut for Zest too. Zest's output and exit code pass through unchanged, and the number of writes and the largest one go to the JSON file its `--summary` names, for a spec to read. The test image has bash (the bash tool needs it), util-linux `script` and tmux, which the screen specs (`proctor/specs/screen.yaml` and others that use the `tmux` commands) run Zest in, so they can check the cursor position and what a resize leaves on screen; a loopback run needs tmux on this machine too, and the zest container sits on an internal Docker network, so Zest under test can reach the simulator but not the internet. The specs without `--autopilot` expect no approval channel: Proctor 0.15.1 and later start every command without a controlling terminal, also in a run started from one, so the suites need at least that; they require the 0.22 series. `proctor/proctor.yaml` allows four instances (`environment.instances.max`), and `make proctor`, the macOS job and the authoritative Linux run use four: each instance is its own copy of the environment, with its own folder and its own simulator ports (`up.sh` gives instance n the ports from 38400 + 10 × (n − 1)), and takes the next spec file from one shared queue, so the scenarios that wait out the 120 s command timeout and the 90 s stream-silence limit no longer hold up the rest. The scenarios add up to about 18 minutes; on four instances the suite takes about six. The authoritative run takes the instance limit from the base commit, not the pull request, and refuses `--instances` above it, so a pull request can't raise its own limit, and the workflow's `--instances` must stay at or below `main`'s `instances.max`. A spec file that relies on another having run first on the same instance must say so with `group:` in `proctor/manifest.yaml`; none does today.

Authoritative runs need CODEOWNERS on the base branch (`.github/CODEOWNERS`) and a `review-override` label, added again after each push, since the approval covers one head. The `main` ruleset (`.github/rulesets/main.json`) requires the `verify`, `Proctor verdict`, `Proctor Docker suite (VM, not authoritative)`, `Proctor on macOS (loopback, not authoritative)`, `Workflow guard`, `Linked issue` and `Breaking label` checks.

## Releasing

Only the owner (`bezmoradi`) can release. `.github/workflows/release.yml` refuses a tag pushed by anyone else, one that isn't `vMAJOR.MINOR.PATCH` (or `-PRERELEASE`), one not on `main`, one that doesn't equal `VERSION` in `cmd/zest/version.go`, one whose newest `CHANGELOG.md` section isn't `## X.Y.Z (YYYY-MM-DD)` for it, a patch release (`Z` above 0) that holds a pull request not labelled `not-breaking` or a `**Breaking:**` entry (`scripts/check-patch-release.sh`), and a commit whose authoritative Proctor run on `main` (its `Proctor verdict` job) didn't pass.

1. Run the release checklist first:
   - Every hand check in `docs/hand-checks.md` is recorded for the commit on macOS, Linux and WSL 2.
   - The eval gate passes, and the baseline report goes with the release ([evals.md](evals.md)).
   - **Mechanism register review (MEC-05).** Go through each row of the [mechanism register](mechanisms.md), even when the default model hasn't changed: an API version, an OS release or a container runtime can change a *world* row. Check that every mechanism in the code has a row and every row still matches the code, and update the "Last reviewed" line.
   - **Journal format (SES-09).** Compare the journal's encoder and decoder (`internal/adapters/journals/jsonl/codec.go`, `wire.go`) with the last release's. If anything written changed, `SchemaVersion` in `internal/core/session/domain/header.go` must already be one above the last release's, since the change that first altered the format raised it ([journal.md](reference/journal.md), Versions, gives the rule), and journal.md's section for that version must list every change; an older Zest must refuse the new files as newer, not report them as damaged.
   - **Default isolation image.** Refresh `DefaultIsolateImage` in `configs/configs.go` to the current `buildpack-deps:trixie` digest (`docker buildx imagetools inspect docker.io/library/buildpack-deps:trixie`), confirm with the same command on the pinned reference that it is a multi-platform index listing `linux/amd64` and `linux/arm64`, then update its row in the pin table, `docs/reference/isolation.md` and the digest in HC-26, and run HC-26.
   - **API changes (PRV-12).** Read Anthropic's API release notes and the Go SDK's changelog (`github.com/anthropics/anthropic-sdk-go`, `CHANGELOG.md`) since the last release. Write down every new stream event, delta, content block or stop reason. For each one Zest handles, add a Proctor spec; for each one it doesn't, check that Zest still fails safely on it (an unknown stop reason ends the run as `unexpected_stop`). Check the price table in `internal/adapters/providers/anthropic` against the published prices and update its date. Put what users notice in the changelog.
2. Set `VERSION` in `cmd/zest/version.go` to the new version (`vX.Y.Z`), rename `## Unreleased` in `CHANGELOG.md` to `## X.Y.Z (YYYY-MM-DD)` (a release needs at least one entry), and merge that to `main`. A version whose section has a `**Breaking:**` entry, or whose pull requests include one labelled `breaking`, can't be a patch release: raise the minor or major version. Wait for the Proctor run of that push to pass.
3. Tag `main` and push the tag:

   ```sh
   git fetch origin && git tag -a vX.Y.Z -m "Zest X.Y.Z" origin/main && git push origin vX.Y.Z
   ```

4. The workflow waits for the Proctor verdict, builds the four archives, the notices file, `install.sh` and `SHA256SUMS` with `scripts/release.sh`, attests them, and creates a draft release. Its notes start with "Breaking changes" (the section's `**Breaking:**` entries, or "None.") and "Changes" (the rest of the section), then the install and verification steps. A second job checks the draft: exactly the built files, unchanged, their checksums, the tag still on the tagged commit, and each file's attestation.
5. The `publish` job runs in the `release` environment. Configure that environment with the owner as required reviewer, so the workflow waits for your approval: look at the draft (`gh release view vX.Y.Z`), then approve the job. It publishes the draft, and the `verify` job downloads the published files and verifies each attestation again.

Never move or delete a pushed tag: a failed release is fixed with a new patch version. The workflow refuses a tag that already has a release.

`scripts/release.sh VERSION OUTDIR` builds the same files locally from a clean checkout; it refuses a dirty working tree and a `VERSION` that differs from `cmd/zest/version.go`. `scripts/install.sh` is a template: `scripts/release-install.sh` writes the version and the four archives' SHA-256 sums into it, and the release attaches the result.
