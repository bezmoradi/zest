# Container isolation (`--isolate`)

With `--isolate`, or `shell.runner = "container"` in the [config file](config.md), Zest runs each `bash` call in a new Docker or Podman container that sees only the project folder and has no network, and runs it **without asking**, unless it matches [the deny list](config.md#the-deny-list), which refuses it first, a [hook asks about it](hooks.md), or it repeats a call whose outcome is unknown. The last two ask even under `--isolate`; under autopilot a repeated call asks only while the [kind](commands.md#what-autopilot-still-asks-for) `repeats` is on. Edits made by the `edit` tool are not isolated: they still ask, as without `--isolate`. The `read` tool reads from Zest itself too, and only inside the project: a path outside it is refused, since the container sees nothing else ([The read tool](read.md)).

**A command can still change or delete any file in the project, and [`/undo`](commands.md#undo) takes back only changes to files git doesn't ignore**. Commit or stash your work before you start an isolated session, and review what changed before you run any of the project's own scripts outside the container. `git status` and `git diff` in the repository you started in can be used for that, since its `.git` and the files its settings name were read-only (see [Git folders and settings](#git-folders-and-settings)); look at anything else that looks like a repository, such as a folder Zest [moved aside](#after-each-command), with `ls` and `cat`, never with git.

## What it needs

- Docker or Podman on `PATH`, working for your user. Zest tries `docker` first, then `podman`. A `docker` program inside the project folder is refused, so a project can't supply its own.
- An image with `bash` in it (see [The image](#the-image)).
- A project path without a comma, a double quote or a line break, since Zest passes it to `--mount`.
- A project folder that isn't your home folder or a folder above it, doesn't hold Zest's config folder, its state folder or the file `--config` names, and isn't inside Zest's config or state folder, where a command could rewrite your sessions.
- A project folder that isn't, and doesn't hold, a temporary or runtime folder (`/tmp`, `/var/tmp`, `$TMPDIR`, `$XDG_RUNTIME_DIR`, `/run/user/<your user ID>`), where other programs keep their sockets.
- A project folder that isn't inside a `.git` folder or a folder git treats as a repository (one that holds `objects` and `refs`, or `HEAD` with a `commondir`). Zest compares the folders both by path, symbolic links resolved, and by identity, so another spelling of the same folder, such as a different letter case on macOS, is refused too. Start Zest in the project's own folder instead.

If any check below fails, Zest refuses to start and says why. It never falls back to running commands on your machine. A refusal because of the project folder or its git settings, such as a folder this list rules out, a symbolic-link `.git`, a `core.hooksPath` Zest can't place or a path holding a comma, exits with code 2, as other usage errors do; a runtime that is missing, broken or fails the probe, a `.git` that appeared while no session watched, or a file Zest can't read exits with code 1.

## What happens at startup

1. Zest checks the project folder against [the list above](#what-it-needs).
2. It lists every `.git` folder and `.git` file beneath the project, nested repositories and worktrees included, in any letter case and with any invisible format character, since macOS's file system opens `.GIT` when git asks for `.git`, and the folder each `.git` file points to when that folder is inside the project. It refuses to start when a `.git` is a symbolic link, when it can't list a folder that you own or could write into, since a `.git` could hide there, or when it can't read a `.git` file or a repository's settings, since those name more folders to protect. It then reads each repository's settings, and those of the repository the project folder sits in, as [Git folders and settings](#git-folders-and-settings) describes.
3. It finds the runtime and asks it for its version (`docker info`, `podman info`), and whether it is rootless. Each question waits at most 30 seconds; a runtime that doesn't answer in that time is reported as such and not asked again in its other flavor's format, and Ctrl+C meanwhile is reported as a cancel.
4. On Linux it lists the filesystems mounted beneath the project.
5. It runs one probe container with exactly the settings every command gets. When the image isn't on this machine, Zest first says so and that the runtime downloads it now, since nothing else shows until it is there; Ctrl+C stops the download. A session you open with `/sessions` or `/new` that needs the image downloads it too: the terminal UI shows the same line and keeps working, and Ctrl+C stops the download and leaves you in the session you were in. In an editor, `$/cancel_request` stops it, and sessions in other folders open meanwhile; requests for the same folder share one download, and when it fails or its request is cancelled, the next one that waits starts its own. The probe pulls the missing image (this is the runtime's network request, not Zest's), writes a file into the project, and reports its `bash` path and version and its process limit (`pids.max` in its cgroup). Zest then checks on your machine that the file belongs to you, and deletes it; before the probe it deletes any such file (`.zest-isolate-probe-` and eight hex digits) an interrupted start left in the project, once it is older than the probe's 10-minute timeout, so a file another Zest's probe is using at that moment, or a file of your own with another name, stays. It refuses to start when the limit isn't 1024, which means the runtime dropped `--pids-limit`, as a rootless runtime on cgroup v1 does. On Linux the probe also checks that no filesystem mounted beneath the project shows inside the container. On macOS, where Docker Desktop shows such a filesystem, for example a disk image attached in a project folder, inside the container, Zest refuses to start isolated while one is mounted beneath the project.

   Docker Desktop on macOS can keep a stale view of a folder that was deleted and created again at the same path, such as a repository cloned again into the same folder; mounting it then fails with "bind source path does not exist", and in tests that stayed so for more than 90 seconds. When the probe fails that way, Zest runs one short container that mounts the nearest parent folder read-only, which may be your home folder, (going further up only while that folder is stale too), with no network, and only changes into the project folder, which refreshes Docker's view; then it runs the probe once more.
6. Zest prints one short line: `--isolate is on: commands run without asking in a Docker container, with no network and only this folder; they can change files here and read .env; /undo can't bring back files git ignores`. In full: each command runs in a new container from the image you set; it can read, change or delete any file in the folder, secrets such as `.env` included; what it prints goes to the model; and `/undo` takes back only changes to files git doesn't ignore, so commit or stash first. When the project's git repository is outside its folder, as for a linked worktree, a submodule, a `git init --separate-git-dir` or a subfolder of a repository, a second line names where it is and says that git commands on that repository fail in the container, which can't see it. A session you open with `/sessions` or `/new` in another folder says so again for that folder. The one-time notice of a first start says what runs in the container and what doesn't, instead of recommending `--isolate`; the first start without `--isolate` still shows the full one.

The `bash` path and version from the probe are what the session records and tells the model. The model is also told that every `.git` is read-only, so it leaves commits, checkouts and stashes to you. The line Zest prints when it ends, `Continue: zest --isolate --resume <id>`, holds `--isolate` when your config file doesn't set the container runner, so it works as printed.

Then, when a session starts or is resumed, Zest refuses it while a container labelled `zest.call` that mounts the project folder still runs a command from another session, such as one an earlier Zest left behind when it crashed, since a `.git` that command makes couldn't be checked. Remove it with `docker rm --force <name>` once you have looked at it, wait for it to end, or resume the session that started it: a container of the session being resumed is left to [recovery](#recovery-after-a-crash).

## What each command gets

Each `bash` call runs `docker run --rm` (or `podman run --rm`) with:

| Setting | Value |
|---|---|
| Name | `zest-<call ID>-<8 random hex digits>`, labelled `zest.call=<call ID>` and `zest.pgid=<process group>` |
| Project folder | bind-mounted read-write at the same path, without the filesystems mounted beneath it (Docker: `bind-recursive=disabled`; Podman: `bind-nonrecursive`) |
| `.git` folders and files found at startup, and the hooks folders and included config files their settings name inside the project | bind-mounted read-only |
| Every folder between the project folder and each of those | bind-mounted read-write at the same path, so a command can't rename it to move a read-only `.git` aside; a command can change what's inside, but can't rename or remove the folder itself |
| Anything else from your machine | nothing: not your home folder (Zest refuses to start in a folder that holds it), not the Docker socket |
| Network | `--network none` (only the loopback interface) |
| Privileges | `--cap-drop ALL`, `--security-opt no-new-privileges` |
| Init process | `--init`, so signals reach the command and its children are reaped |
| Container's own files | `--read-only`: outside the project and `/tmp`, a command can't write the image's files, so it can't fill the runtime's disk there |
| Processes | `--pids-limit 1024`: at most 1024 processes and threads at once, so a fork bomb stops there. It is lower than the 2048 that Podman's `containers.conf` sets by default; Docker has none by default |
| Cgroup namespace | `--cgroupns private`, so the probe reads the container's own `pids.max` even when the daemon's default is the host's cgroup namespace (`default-cgroupns-mode: host`) |
| `/tmp` | a 512 MiB tmpfs |
| User | your user and group ID on rootful Docker and Podman (`--user`), `--userns=keep-id` on rootless Podman, and the container's root user on rootless Docker, which maps to you |
| Environment | `HOME=/tmp`, `LANG=C.UTF-8`, `TERM=dumb`, `GIT_TERMINAL_PROMPT=0`, `GIT_EDITOR=false`, `GIT_SEQUENCE_EDITOR=false`, `AGENT=zest`, `ZEST=1`, plus the image's own variables such as `PATH`. Your variables, the API key among them, never enter the container. The time zone is the image's, UTC unless it sets another, whatever your machine has |
| Logs | `--log-driver none`, so the runtime keeps no copy of the output |
| Image | `--pull=never` after the probe, so no call pulls |

The commands of [`[[ui.items]]`](config.md#items-of-your-own-beside-the-input) are off, since every answer would need a container of its own, and Zest says so at start.

A [command tool](command-tools.md) call and a [hook](hooks.md) run the same way, each in a new container: the container's `bash` starts the program with `exec` and its argument list as separate arguments, never as a shell line, and a hook gets its JSON input on stdin through `docker run --interactive`. A hook's container is named `zest-hook-<event>-...`, or `zest-<call ID>-hook-...` for a `before_tool` or `after_tool` hook, and the `.git` checks below run after it too. Command tool calls run without asking, like `bash` calls.

The working folder is the project folder. The runtime's own client (`docker`, `podman`) runs on your machine with your environment minus the API key, as a command without `--isolate` would, and minus the functions you exported from bash.

Exit code 137 means that something killed the command, such as `kill -9` or the runtime's machine running out of memory: Zest sets no memory limit, but Docker Desktop's virtual machine has one of its own.

On timeout or Ctrl+C, the command gets SIGTERM and up to 2 seconds to end, as without `--isolate`. Then Zest removes the container by name (`docker rm --force`), because stopping the client doesn't reliably stop the processes inside. The signal reaches the command's shell, or the program it became, and the container ends with it, so another program the shell started gets no time of its own; a `trap` in the command, or `exec` before its last program, lets it end in order. A second Ctrl+C removes every running container at once, then checks the `.git` entries as [After each command](#after-each-command) says before Zest exits; when the runtime is slow to answer, Zest says it is stopping commands and removing their containers, and waits for that before it exits.

## Background commands

A `bash` call with `background` runs in a container of its own with the settings above, as a [background shell](background-shells.md). `shell_stop`, `/shells stop` and the end of the session stop it the same way, with SIGTERM and up to 2 seconds, and remove its container. When the shell has ended, the next `shell_output` or `shell_stop` checks the `.git` entries as below, and a change is added to what it returns and ends the session's commands.

Nothing outside the container reaches a server started in it: not your browser, not another command and not a test on your machine. Zest tells the model so, and to run a server and what uses it in one command.

## After each command

When each command's container has ended, Zest lists the `.git` entries beneath the project again and compares them with the ones it found at startup:

- A `.git` that wasn't there at startup is renamed on your machine to `zest-quarantined-git-<call ID>` in the same folder, so git no longer finds it, before anything else runs. That includes one you or another program made in the project during the session.
- A `.git` found at startup that is gone, or that changed type, such as a folder replaced by a file, is a change.
- A folder Zest can't list, when you own it or could write into it, can't be checked, so it counts as a change too.

Listing the project again takes longer the more files it has. On any change, the run ends with an error that names the path and, for a moved `.git`, where it went, and every later command in that session is refused; start a new session once you have looked at it. If you made a moved `.git` yourself, such as with `git clone` in another terminal, rename it back to `.git` before you start that session. Look inside a moved `.git` with `ls` and `cat`, not with git: its settings can run any program. Running git with `-c core.fsmonitor=false -c core.hooksPath=/dev/null` isn't enough, since `core.pager`, `diff.external`, textconv and filter drivers still run.

## Git folders and settings

A repository's own settings can run programs on your machine when you run git there, so isolation keeps them out of a command's reach:

- Every `.git` folder and `.git` file found at startup is read-only, and so are the folders a `.git` file points to inside the project.
- Zest reads, without running git, each repository's `config` (and a worktree's `config.worktree` and its main repository's `config`), the files their `include.path` and `includeIf` entries name, and the settings of the repository the project folder sits in when that is above it. A `core.hooksPath` folder or included file inside the project is mounted read-only. A path that starts with `~user/` is read as that user's home folder; one in the `%(prefix)/` form, or with a `~user/` of a user this machine doesn't know, stops Zest at startup, since Zest can't tell where it points. One that doesn't exist yet stops Zest at startup, since a command could create it; create it, or change the setting, before you start.
- A `.git` that is a symbolic link stops Zest at startup: the link itself can't be made read-only, so a command could point it somewhere else. So does a `.git` file, `core.hooksPath` or include that names a path inside the project through a symbolic link, or one that doesn't exist yet.

## The image

The default image is `buildpack-deps:trixie` from Docker Hub, pinned by digest:

```text
docker.io/library/buildpack-deps:trixie@sha256:9ee2912b56201d736f585ef31f2ded84cd003b072c500d771d754d02c7f66dcc
```

It is an official Debian 13 image with `bash`, `git`, `curl`, `make`, a C compiler and common development headers, but no language toolchain such as Go, Node.js or Python packages. It is large (several hundred MB), and the first isolated start pulls it.

Choose another image with `isolate.image` in the [config file](config.md). It must be an image reference such as `name`, `name:tag`, `registry.example.com:5000/team/name:tag` or `name@sha256:<digest>`; anything else, a reference starting with a dash included, stops Zest with exit code 2:

```toml
[isolate]
image = "golang:1.27.5-bookworm"
```

The image needs `bash`. Alpine-based images don't have it unless you add it.

### Installing packages

Install packages yourself, outside the container. Zest tells the model never to install or reinstall any under `--isolate`, and to name a missing one to you instead, for three reasons:

- The download fails, since commands have no network, often only after a minute of retries.
- A clean install, such as `npm ci`, deletes the packages the project already has before it downloads the new ones, so it leaves the project broken on your machine too. [`/undo`](commands.md#undo) doesn't bring back a folder git ignores, such as `node_modules`.
- Packages with compiled parts belong to one operating system: those installed on a Mac can't run in the Linux container (`Exec format error`), and those installed in the container can't run on a Mac.

This is an instruction to the model, not a block: an install command still runs without asking when the model sends one. To refuse them, put them on [the deny list](config.md#the-deny-list), such as `{ prefix = ["npm", "ci"] }`, which holds under `--isolate` too. For packages the container needs, use an image that holds them.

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

- **Project files.** A command can change or delete any file in the project with no prompt, including build scripts such as `Makefile`, `package.json` or `.envrc` that run later on your machine when you run them. Review the changes before you run project scripts outside the container.
- **Repositories by another name.** Zest looks for entries named `.git`. Git also treats a folder that holds `HEAD`, `objects` and `refs` as a repository when you run git inside it, whatever the folder is called. Such a bare repository is writable, both one a command creates and one the project already had, so don't run git inside one after an isolated session without looking at it first.
- **Secrets in the project.** A command can read every file in the project, including secrets such as `.env`, without asking, and its output goes to the model.
- **Sockets in the project.** `--network none` covers network connections only. A Unix socket or FIFO inside the project folder reaches whatever program serves it, as you; on Linux that includes a host service's socket. Zest refuses temporary and runtime folders as the project folder for this reason.
- **Git settings outside the repository.** Zest reads only the repositories' own config files and the files they include. A relative `core.hooksPath` in your global or system git config, or one set through `GIT_CONFIG_*` variables, isn't read; neither is a setting such as `core.fsmonitor` or a filter driver that names a program inside the project, which is ordinary project content.
- **Container escapes.** The container is as strong as the runtime and the kernel. A flaw in either can let a command out.
- **macOS.** Docker Desktop and Podman run containers in a Linux virtual machine; the project folder is shared into it through the runtime's file sharing. The Linux check for filesystems mounted beneath the project doesn't apply there, since anything below the project folder on macOS, a mounted volume included, would be visible inside the container: Zest refuses to start isolated while a filesystem is mounted beneath the project, as step 5 above says.
- **Network.** There is none for commands. The runtime itself may pull the image at startup. An [extension](extensions.md)'s granted `http` door still reaches the network from Zest's own process, outside the container.
- **Your own commands.** One you type with [`!` or `!!`](commands.md#your-own-shell-commands) runs in a container too, with the same limits.
- **Screens and suggestions of extensions.** Their [`/` commands and completions](extensions.md#command) are off; typing such a command says so.
- **Extensions' commands.** A command an extension runs through its `exec` door runs in a container like a `bash` call, but doesn't skip approval: the deny list, the allowlist and what autopilot would ask about apply to it as without `--isolate`.
- **Extensions' files.** An extension's `files` grants are mounted only when they name `{project}`, and what the container keeps read-only (every `.git`, its hooks and the config files its settings name) is read-only through the door too, also under another spelling the disk takes for the same name, and a folder that holds any of it can't be renamed, so an extension can't plant a git hook that later runs on your machine. Its other folders aren't there for it at all.
- **Edits.** The `edit` tool writes from Zest itself on your machine, with the normal approval rules: each asks, unless autopilot is on and the edit isn't of [a kind you chose](commands.md#what-autopilot-still-asks-for).
- **Resources.** Zest sets no CPU or memory limit; a command can use as much of them as the runtime allows. Only the number of processes is limited, to 1024, and `/tmp` to 512 MiB; the container's own files are read-only.

## Recovery after a crash

If Zest stops while an isolated command runs, the container can keep running without its client. A session records that its commands ran isolated, so resuming it without `--isolate` is refused, and recovery always looks for the container: a running container labelled with the call's ID and process group, mounting the project folder, and created between 5 seconds before and 2 minutes after that call's start means the call is still running. A background command is found the same way. In the interactive UI, choosing to terminate it removes the container; `zest --print --resume` reports it and exits 1 without stopping it. `docker ps --filter label=zest.call` lists such containers. While one runs, other isolated sessions in the same project refuse to start.

A `.git` an interrupted command made is caught at the next isolated start in the project, by any session. Zest keeps the list of the project's `.git` entries in a private file in its state folder, `isolate/<SHA-256 of the project path>`, written whole and renamed into place: at every isolated start, when the first command starts (marked as running), and after each `.git` check (marked as running while another command still runs, otherwise not). When an isolated start finds the list marked as running, an isolated command ran without Zest checking after it, as when Zest crashed, was killed, or exited on a second Ctrl+C before the check finished. Zest then compares the project with the list as [After each command](#after-each-command) does: a `.git` that wasn't on it is renamed to `zest-quarantined-git-found-at-start`, and the start is refused with a message naming each change; the list is saved again, so the next start runs. A `.git` you make between isolated sessions that ended normally is left alone. A list Zest can't read stops the start and names the file.

## Start time per call

A container adds about 0.16 s to each call, measured with Docker Desktop on Apple silicon.
