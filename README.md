# Zest

Zest is a small, open-source coding agent for the terminal, written in Go. You type a request, and Claude works in your project through two tools, `bash` and `edit`. Zest shows every action before it runs and records every action, so a crash never makes it run twice.

**Status: under development.** Nothing beyond `zest version` works yet. Don't use it on a project you care about.

## Build

Zest needs Go 1.27.5 or later.

```text
$ make build
$ ./zest version
```

## Development

`make check` runs formatting, `go vet`, the linters, the comment check and the architecture check. `make proctor` builds Zest and runs its Proctor specifications. See [docs/development.md](docs/development.md).

## License

MIT. See [LICENSE](LICENSE).
