#!/bin/sh

# If VERSION is not set, try to get it from git tags, fallback to "dev"
if [ -z "$VERSION" ]; then
    VERSION=$(git describe --tags 2>/dev/null || echo "dev")
fi

BUILD_TIME=$(date -u +'%Y-%m-%dT%H:%M:%SZ')
GIT_COMMIT=$(git rev-parse HEAD 2>/dev/null || echo "None / build outside repository")
OUTPUT=${1:-motdy}

# Static binary: without this, native Linux builds link against libc.
export CGO_ENABLED=0

go build -ldflags="-s -w \
    -X motdy/internal/buildinfo.Version=$VERSION \
    -X motdy/internal/buildinfo.BuildTime=$BUILD_TIME \
    -X motdy/internal/buildinfo.GitCommit=$GIT_COMMIT" \
    -o "$OUTPUT" ./cmd/motdy
