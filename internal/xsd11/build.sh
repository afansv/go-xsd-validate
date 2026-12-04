#!/bin/sh
set -eu

# Use the same Rust host and paths in CI and on developer machines.
tmp=$(mktemp internal/xsd11/xsd11.wasm.XXXXXX)
trap 'rm -f "$tmp"' EXIT
docker run --rm --platform linux/arm64 --workdir /build \
    --volume "$PWD/internal/xsd11:/src:ro" \
    rust:1.100.1-slim@sha256:391b75c3f92c9be38199a8c5b93a4e05394f1b33e288aac99f327706f918a578 sh -ec '
    cp -R /src/Cargo.toml /src/Cargo.lock /src/src .
    rustup target add wasm32-wasip1 >&2
    cargo build --locked --release --target wasm32-wasip1 >&2
    cat target/wasm32-wasip1/release/xsd11.wasm
' > "$tmp"
chmod 644 "$tmp"
mv "$tmp" internal/xsd11/xsd11.wasm
