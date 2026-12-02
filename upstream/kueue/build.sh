#!/usr/bin/env bash
# shellcheck disable=SC1091

set -eou pipefail

. utils.sh

apply_patches

GO_BUILD_ENV="CGO_ENABLED=0 GOFIPS140=certified GOFLAGS=-tags=strictfipsruntime,no_openssl GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64}" make -C src build
