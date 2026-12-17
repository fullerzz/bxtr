_default:
    @just --list

build:
    mkdir -p bin
    go build -o bin/bxtr .

# Build and install bxtr in ~/.local/bin
install: build
    mkdir -p "$HOME/.local/bin"
    install -m 755 bin/bxtr "$HOME/.local/bin/bxtr"

fmt:
    mise exec -- golangci-lint fmt ./...

fmt-check:
    mise exec -- golangci-lint fmt --diff ./...

lint:
    mise exec -- golangci-lint run ./...

# Lint shell scripts
lint-shell:
    git ls-files --cached --others --exclude-standard -z '*.sh' '*.bash' | xargs -0 mise exec -- shellcheck
    @awk '/^[[:space:]]*#[[:space:]]*shellcheck .*disable=.*(2016|all)/ { print FILENAME ":" FNR ": keep SC2016 enabled"; exit 1 }' .github/scripts/test-release-ref.sh

# Lint GitHub Actions workflows
lint-actions *args:
    mise exec -- jactionlint {{ args }}

test:
    mise exec -- gotestsum --format-icons=octicons --format=pkgname -- -race ./...

# Check the release workflow and run its tag checkout and install notes
test-release-ref:
    bash .github/scripts/test-release-ref.sh

check: fmt-check lint lint-shell lint-actions test test-release-ref build

# Preview the changelog on stdout, optionally as the next release version
preview-changelog $version='':
    #!/usr/bin/env bash
    set -euo pipefail

    if [[ -z "${GITHUB_TOKEN:-}" ]]; then
        echo "GITHUB_TOKEN is required for GitHub changelog metadata" >&2
        exit 1
    fi

    if [[ -n "$version" ]]; then
        mise exec -- git-cliff --tag "$version"
    else
        mise exec -- git-cliff
    fi

# Check main, tag it, commit the changelog, and push both to start the release
[confirm("Create and push release " + tag + "?")]
release $tag:
    #!/usr/bin/env bash
    set -euo pipefail

    version_re='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
    if [[ ! "$tag" =~ $version_re ]]; then
        echo "Release tag must be vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-PRERELEASE, got: $tag" >&2
        exit 1
    fi
    current_branch=$(git branch --show-current)
    if [[ "$current_branch" != "main" ]]; then
        echo "Releases must be created from main, got: ${current_branch:-detached HEAD}" >&2
        exit 1
    fi
    if [[ -n "$(git status --porcelain)" ]]; then
        echo "Working tree must be clean before releasing" >&2
        exit 1
    fi
    git fetch origin main
    if [[ "$(git rev-parse HEAD)" != "$(git rev-parse origin/main)" ]]; then
        echo "main must match origin/main before releasing" >&2
        exit 1
    fi
    if git rev-parse --verify --quiet "refs/tags/$tag" >/dev/null; then
        echo "Tag already exists: $tag" >&2
        exit 1
    fi
    if [[ -z "${GITHUB_TOKEN:-}" ]]; then
        echo "GITHUB_TOKEN is required for GitHub changelog metadata" >&2
        exit 1
    fi

    just check
    ./bin/bxtr --version
    # The tag names the tested commit, and the changelog commit follows it.
    # git-cliff runs after tagging so that it dates the release as the
    # Changelog workflow does, from the tag rather than from today.
    git tag -a "$tag" -m "Release $tag"
    if ! mise exec -- git-cliff --output CHANGELOG.md ||
        ! grep -Fq "## ${tag} " CHANGELOG.md; then
        echo "Generated changelog is missing $tag" >&2
        git tag -d "$tag"
        git restore -- CHANGELOG.md
        exit 1
    fi
    git add CHANGELOG.md
    if ! git commit -m "docs(CHANGELOG): update CHANGELOG.md"; then
        git tag -d "$tag"
        git restore --staged --worktree -- CHANGELOG.md
        exit 1
    fi
    git push --atomic origin HEAD "refs/tags/$tag"

# Verify the built CLI against an isolated local Git repository
verify $scenario: build
    @test "$scenario" = revisions || { echo "Usage: just verify revisions" >&2; exit 2; }
    env -i PATH="$PATH" bash tests/revisions.sh

acceptance: build
    tests/acceptance.sh ./bin/bxtr

# Build the documentation site and fail on warnings
build-docs:
    uv run --locked zensical build --clean --strict

# Preview the documentation site locally
serve-docs:
    uv run --locked zensical serve
