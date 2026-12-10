# Container isolation (`--isolate`)

With `--isolate`, or `shell.runner = "container"` in the [config file](config.md), Zest runs each `bash` call in a new Docker or Podman container that sees only the project folder and has no network, and runs it **without asking** (ISO-01 to ISO-06). Edits made by the `edit` tool are not isolated: they still ask, as without `--isolate`.

**A command can still change or delete any file in the project, and Zest has no undo** (D-47). Commit or stash your work before you start an isolated session, and review what changed (`git status`, `git diff`) before you run any of the project's own scripts outside the container.

## What it needs

- Docker or Podman on `PATH`, working for your user. Zest tries `docker` first, then `podman`. A `docker` program inside the project folder is refused, so a project can't supply its own.
- An image with `bash` in it (see [The image](#the-image)).
- A project path without a comma, a double quote or a line break, since Zest passes it to `--mount`.

If any check below fails, Zest refuses to start and says why. It never falls back to running commands on your machine.

## What happens at startup

1. Zest finds the runtime and asks it for its version (`docker info`, `podman info`), and whether it is rootless.
2. It lists every `.git` folder and `.git` file beneath the project, nested repositories and worktrees included, and the folder each `.git` file or link points to when that folder is inside the project.
3. On Linux it lists the filesystems mounted beneath the project.
4. It runs one probe container with exactly the settings every command gets. The probe pulls the image if it is missing (this is the runtime's network request, not Zest's), writes a file into the project, and reports its `bash` path and version. Zest then checks on your machine that the file belongs to you, and deletes it. On Linux the probe also checks that no filesystem mounted beneath the project shows inside the container.

   Docker Desktop on macOS can keep a stale view of a folder that was deleted and created again at the same path, such as a repository cloned again into the same folder; mounting it then fails with "bind source path does not exist", and in tests that stayed so for more than 90 seconds. When the probe fails that way, Zest runs one short container that mounts the nearest parent folder read-only, with no network, and only changes into the project folder, which refreshes Docker's view; then it runs the probe once more.
5. Zest prints one line saying what isolation does and doesn't contain.

The `bash` path and version from the probe are what the session records and tells the model.

## What each command gets

Each `bash` call runs `docker run --rm` (or `podman run --rm`) with:

| Setting | Value |
|---|---|
| Name | `zest-<call ID>-<8 random hex digits>`, labelled `zest.call=<call ID>` and `zest.pgid=<process group>` |
| Project folder | bind-mounted read-write at the same path, without the filesystems mounted beneath it (Docker: `bind-recursive=disabled`; Podman: `bind-nonrecursive`) |
| `.git` folders and files found at startup | bind-mounted read-only |
| Anything else from your machine | nothing: not your home folder, not the Docker socket |
| Network | `--network none` (only the loopback interface) |
| Privileges | `--cap-drop ALL`, `--security-opt no-new-privileges` |
| Init process | `--init`, so signals reach the command and its children are reaped |
| `/tmp` | a 512 MB tmpfs |
| User | your user and group ID on rootful Docker and Podman (`--user`), `--userns=keep-id` on rootless Podman, and the container's root user on rootless Docker, which maps to you |
| Environment | `HOME=/tmp`, `LANG=C.UTF-8`, `TERM=dumb`, `GIT_TERMINAL_PROMPT=0`, plus the image's own variables such as `PATH`. Your variables, the API key among them, never enter the container |
| Logs | `--log-driver none`, so the runtime keeps no copy of the output |
| Image | `--pull=never` after the probe, so no call pulls |

The working folder is the project folder. The runtime's own client (`docker`, `podman`) runs on your machine with your environment minus the API key, as a command without `--isolate` would.

On timeout or Ctrl+C, Zest stops the container by name (`docker kill`) and removes it, because stopping the client doesn't reliably stop the processes inside. A second Ctrl+C removes every running container at once.

## The image

The default image is `buildpack-deps:trixie` from Docker Hub, pinned by digest:

```text
docker.io/library/buildpack-deps:trixie@sha256:53cc146418fe93a530d1e2dc2deac5ed5b075e3612d5e17ab3b5f6bfaade48fb
```

It is an official Debian 13 image with `bash`, `git`, `curl`, `make`, a C compiler and common development headers, but no language toolchain such as Go, Node.js or Python packages. It is large (several hundred MB), and the first isolated start pulls it.

Choose another image with `isolate.image` in the [config file](config.md). It must be an image reference such as `name`, `name:tag`, `registry.example.com:5000/team/name:tag` or `name@sha256:<digest>`; anything else, a reference starting with a dash included, stops Zest with exit code 2:

```toml
[isolate]
image = "golang:1.27.5-bookworm"
```

The image needs `bash`. Alpine-based images don't have it unless you add it.

### Using your project's own image

Commands have no network, so `go mod download`, `npm install` and `pip install` fail inside the container unless the image or the project already holds the dependencies. Build an image that holds your toolchain and dependencies, then point Zest at it:

```dockerfile
FROM golang:1.27.5-bookworm
WORKDIR /deps
COPY go.mod go.sum ./
RUN go mod download
```

```sh
docker build -t myproject-dev .
```

```toml
[isolate]
image = "myproject-dev"
```

`--config <path>` points Zest at another config file, so one file per project image works too: `zest --config ~/zest-myproject.toml --isolate`.

Commands run as your user ID, not as the image's user (except on rootless Docker, where they run as the container's root), so anything they write outside the project, such as a module cache, must be writable by any user or live under `/tmp`. For Go, `GOMODCACHE` in the image's `ENV` pointing at a world-readable folder lets builds read the cached modules; `GOCACHE=/tmp/go-build` keeps the build cache writable. Pin the image by digest if you want every session to use the same one.

## What isolation doesn't cover

- **Project files.** A command can change or delete any file in the project with no prompt and no undo, including build scripts such as `Makefile`, `package.json` or `.envrc` that run later on your machine when you run them. Review the changes before you run project scripts outside the container.
- **`.git` created during the session.** Only the `.git` folders and files found at startup are read-only. A repository a command creates later (`git init sub`) is writable for the rest of the session, so treat any new `.git` with the same care as a build script.
- **Container escapes.** The container is as strong as the runtime and the kernel. A flaw in either can let a command out.
- **macOS.** Docker Desktop and Podman run containers in a Linux virtual machine; the project folder is shared into it through the runtime's file sharing. The Linux check for filesystems mounted beneath the project doesn't apply there: anything below the project folder on macOS, a mounted volume included, is visible inside the container.
- **Network.** There is none. The runtime itself may pull the image at startup.
- **Edits.** The `edit` tool writes from Zest itself on your machine, with the normal approval rules; protected paths such as `.git/` always ask (D-42).
- **Resources.** Zest sets no CPU, memory or process limit; a command can use as much as the runtime allows.

## Recovery after a crash

If Zest stops while an isolated command runs, the container can keep running without its client. When you resume the session interactively with `--isolate`, recovery looks for a running container labelled with the call's process group and created within two minutes of that call's start, and reports the call as still running; choosing to terminate it removes the container. Unresolved: `zest --print --resume` doesn't look for the container yet, and without `--isolate` recovery sees only the runtime's client process, so a container whose client has exited is reported as finished with its outcome unknown and keeps running until it ends; `docker ps --filter label=zest.call` lists such containers.

## Start time per call

Measured with the settings above and `debian:bookworm-slim` running `true`, ten calls each (ISO-07):

| Runtime | Platform | Version | Mean per call |
|---|---|---|---|
| Docker Desktop | macOS 26.5, Apple silicon | Docker 29.9.3 | 0.16 s |
| Docker | Linux | not measured yet | hand check HC-14 |
| Podman, rootless | Linux | not measured yet | hand check HC-14 |
