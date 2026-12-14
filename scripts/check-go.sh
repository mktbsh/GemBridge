#!/usr/bin/env bash
# Shared, noninteractive checks for the Go preview (Bash 3.2+ or Git Bash).
set -euo pipefail
cd "$(dirname "$0")/.."

if (( $# > 1 )) || [[ $# == 1 && $1 != --race ]]; then
    echo "Usage: bash scripts/check-go.sh [--race]" >&2
    exit 2
fi

stage=setup
tmp=
finish() {
    local status=$?
    if [[ -n $tmp ]]; then rm -rf -- "$tmp"; fi
    if (( status != 0 )); then
        printf '[FAIL] %s (exit=%s); subsequent checks not run\n' "$stage" "$status" >&2
    else
        echo '[PASS] Go preview checks (exit=0)'
    fi
}
trap finish EXIT
step() {
    stage=$1
    shift
    printf '[RUN] %s\n' "$stage"
    "$@"
    printf '[PASS] %s (exit=0)\n' "$stage"
}

# Do not inherit a parent go.work, user-specific build flags or test overrides.
unset GEMBRIDGE_TEST_STDIO_ROOT GEMBRIDGE_TEST_BINARY
export GOWORK=off GOFLAGS='' GOENV=off
version=$(<.go-version)
export GOTOOLCHAIN="go$version"
go version
test "$(go env GOVERSION)" = "$GOTOOLCHAIN"
go env -json GOHOSTOS GOHOSTARCH GOOS GOARCH CGO_ENABLED GOTOOLCHAIN GOENV GOWORK GOFLAGS
if [[ $(go env GOHOSTOS) != "$(go env GOOS)" || $(go env GOHOSTARCH) != "$(go env GOARCH)" ]]; then
    echo "Native test execution required; unset GOOS and GOARCH." >&2
    exit 2
fi
goroot=$(go env GOROOT)
tmp=$(mktemp -d)
binary="$tmp/gembridge-ro"
if [[ $(go env GOHOSTOS) == windows ]]; then
    goroot=$(cygpath -u "$goroot")
    binary=$(cygpath -m "$binary.exe")
fi
printf '[PASS] setup (exit=0)\n'

check_format() {
    local changed
    changed=$("$goroot/bin/gofmt" -l cmd internal)
    if [[ -n $changed ]]; then
        printf 'Run gofmt on:\n%s\n' "$changed" >&2
        return 1
    fi
}

step format check_format
step module-tidy go mod tidy -diff
step module-verify go mod verify
step vet go vet -mod=readonly ./...
step tests go test -v -mod=readonly -count=1 ./...
step build go build -mod=readonly -trimpath -o "$binary" ./cmd/gembridge-ro
step build-id go tool buildid "$binary"
# Reuse the same MCP assertions against the actual distributable, not a test helper.
smoke() {
    GEMBRIDGE_TEST_BINARY="$binary" go test -v -mod=readonly -count=1 -run '^TestStdio$' ./cmd/gembridge-ro | tee "$tmp/stdio.log"
    # go test returns zero even if a test has been removed or renamed.
    grep -q '^--- PASS: TestStdio ' "$tmp/stdio.log"
    grep -q 'testing built gembridge-ro over stdio' "$tmp/stdio.log"
}
step stdio smoke
if [[ ${1:-} == --race ]]; then
    step race go test -race -mod=readonly -count=1 -v ./...
else
    echo '[SKIP] race (pass --race to enable)'
fi
