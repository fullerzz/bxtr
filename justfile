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
    git ls-files -z '*.sh' '*.bash' | xargs -0 mise exec -- shellcheck

# Lint GitHub Actions workflows
lint-actions *args:
    mise exec -- jactionlint {{ args }}

test:
    mise exec -- gotestsum --format-icons=octicons --format=pkgname -- -race ./...

# Check the release workflow and run its tag checkout and install notes
test-release-ref:
    bash .github/scripts/test-release-ref.sh

check: fmt-check lint lint-shell lint-actions test test-release-ref build

acceptance: build
    tests/acceptance.sh ./bin/bxtr

# Build the documentation site and fail on warnings
build-docs:
    uv run --locked zensical build --clean --strict

# Preview the documentation site locally
serve-docs:
    uv run --locked zensical serve
