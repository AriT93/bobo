#!/bin/bash
set -euo pipefail

binary=${1:?usage: build-sbom.sh BINARY OUTPUT TAG}
output=${2:?usage: build-sbom.sh BINARY OUTPUT TAG}
tag=${3:?usage: build-sbom.sh BINARY OUTPUT TAG}

# Short PURLs avoid host GOOS/GOARCH qualifiers in cross-compiled SBOMs.
# Binary target settings are still recorded in the build metadata.
go run github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@v1.12.0 bin \
    -json -std -noserial -notimestamp -short-purls -output "$output" "$binary"
go version -m -json "$binary" | go run ./internal/tools/check-sbom "$output" "$tag"
