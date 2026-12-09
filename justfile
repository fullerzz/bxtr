_default:
    @just --list

build:
    mkdir -p bin
    go build -o bin/bxtr .

fmt:
    mise exec -- golangci-lint fmt ./...

fmt-check:
    mise exec -- golangci-lint fmt --diff ./...

lint:
    mise exec -- golangci-lint run ./...

test:
    mise exec -- gotestsum --format-icons=octicons --format=pkgname -- -race ./...

check: fmt-check lint test build

acceptance: build
    tests/acceptance.sh ./bin/bxtr
