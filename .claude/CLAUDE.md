# AGENTS

This repository hosts `airlock`, a CLI that gives developers and their AI assistants access to private
resources: databases, EKS clusters, caches and AWS data, served on `localhost` for tools and as guarded
MCP servers for assistants. SSM port forwarding through a jumphost is one of the ways it reaches them.

## Scope and goals

- Provide a stable command-line interface with Cobra.
- Provide a terminal UI foundation with Bubble Tea, Bubbles, and Lipgloss.
- Keep business logic out of command wiring when possible.

## Architecture guidelines

- Keep executable entrypoint in `cmd/airlock`.
- Keep command definitions in `internal/cli`.
- Keep TUI concerns in `internal/ui`.
- Favor small focused files and explicit function names.
- Only `internal/cli` reads the config file; other packages receive plain values.
- Keep company-specific conventions out of the code: they belong in `config.json`.

## Command conventions

- Command names must be kebab-case.
- New commands should expose `new<Command>Cmd()` constructor functions.
- Command handlers should be thin and delegate to reusable functions/services.
- Placeholder behavior for unfinished commands should be explicit and non-failing.

## TUI conventions

- Root command with no subcommand should launch interactive selection.
- TUI state should remain deterministic and testable.
- Styles should be centralized in a single styles module.

## Build and quality

- Use `make fmt`, `make vet`, `make lint`, and `make test` before submitting changes.
- Keep `go.mod` and `go.sum` tidy.
- `make lint` must pass.
- Do not commit generated binaries.

## Releases and versioning

- Every push to `main` releases a semantic version `vX.Y.Z`, computed by semantic-release
  (`.releaserc.yaml`, run by `.github/workflows/release.yml`). Never create release tags by hand.
  A push that changes only the website (`site/`, `.github/workflows/site.yml`) releases nothing:
  `release.yml` ignores those paths.
- Pull requests are squashed, so the PR title decides the version: it must be a conventional
  commit. Breaking change (`feat!:` or `BREAKING CHANGE:` in the body) → major, `feat` → minor,
  any other type (`fix`, `docs`, `chore`…) → patch. A non-conventional title releases nothing.
- `airlock version` reads the tag Go records in the binary (`internal/version`): do not inject
  the version with ldflags. Builds after a release carry a pseudo-version that orders before the
  next release.
- The desktop app (`desktop/`) is a Go module of its own, for which Go records no tag: `make dist`
  gives it the release tag with `-ldflags -X main.releaseVersion`. It is built on a macOS runner
  (the `desktop` job of `release.yml`) and attached by GoReleaser before the release is published.
- `airlock update` compares versions with `golang.org/x/mod/semver` (`internal/selfupdate`).
- Archives keep the `v` in their name (`airlock_<tag>_<os>_<arch>`, `.goreleaser.yaml`): binaries
  from before v1.0.0 (`YYYYMMDD-<sha>`), the install scripts and `airlock update` rely on it.
- Releases are created as drafts and published once the archives are attached: keep that order.

## Safety and change management

- Avoid destructive git operations.
- Preserve unrelated user changes.
- Prefer additive changes and clear migration paths.
