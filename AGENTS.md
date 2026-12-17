# Repository Guidelines

## Project Structure

Baxter (`bxtr`) is a Go CLI for managing Rex plugins from public GitHub repositories. Start in `main.go` to trace a command from argument parsing through installation or execution.

`cli.go` declares the commands. `commands.go` implements `add`, `remove`, `update`, and `self-update`, and `doctor.go` implements `doctor`. `main.go` holds the activation pipeline they share.

- `internal/plugins/` reads Lua declarations, edits the text of `plugins.lua`, generates the Rex loader, and validates candidate configurations.
- `internal/store/` resolves Git revisions, lists remote branches and tags, verifies cached checkouts, and manages the portable lockfile, activation, and recovery.
- `internal/selfupdate/` downloads a Baxter release, checks it against its checksums, and replaces the executable.
- `internal/executable/` resolves plugin executables through mise, handles explicit tool installation, and verifies GitHub artifact attestations for declared signers.
- `.github/workflows/release.yml` builds, attests, and publishes Baxter's own release archives. `.github/scripts/test-release-ref.sh` guards it.
- `cliff.toml` configures git-cliff, which writes `CHANGELOG.md` and the release notes' changelog. `.github/workflows/changelog.yml` commits `CHANGELOG.md` to `main` when a tag is pushed.

Go tests live beside the code they exercise. The end-to-end fixture is `tests/acceptance.sh`. See `docs/leaf.md` for a working Leaf declaration.

## Build and Development

Run `mise install` to provision the pinned tools. With mise active, use these recipes from the repository root:

- `just build` produces `bin/bxtr`. Run `./bin/bxtr --help` to inspect the CLI.
- `just fmt` applies gofmt and goimports. `just fmt-check` reports formatting differences.
- `just check` checks formatting, runs golangci-lint and jactionlint, race-enabled tests, and the release workflow test, then builds the binary. Without shell activation, use `mise exec -- just check`.
- `just preview-changelog vX.Y.Z` prints the changelog with git-cliff, and `just release vX.Y.Z` tags and pushes a release. Both need `GITHUB_TOKEN`. Don't edit `CHANGELOG.md` by hand: git-cliff regenerates it from the commit history.

## Style and Testing

Follow `.editorconfig`: use tabs in Go, two spaces in shell, TOML, and YAML, and four spaces in the justfile. Use LF line endings and end files with a newline.

Use Go’s `testing` package. Name files `*_test.go` and functions `TestBehavior`. Run a focused package with `go test ./internal/store`, or run the full race-enabled suite with `just test`. For Rex integration changes, run `just acceptance` with Git, mise, and Rex on PATH. It downloads Leaf and exercises installation, reload, and cleanup on a disposable server.

## Commits and Pull Requests

Use an imperative Conventional Commit subject, such as `feat: add a plugin command` or `chore: update lint tooling`. Follow the PR template: explain what changed and why, link the related issue or write `N/A`, and list the checks you ran. Include CLI output or screenshots when they clarify a user-facing change.
