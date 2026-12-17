#!/bin/sh
set -eu
image=sqlc/sqlc:1.31.1@sha256:70f53171d27b2424e9358869975455a6e955a5aa8e58a998a270a6e34e525537
tmp=$(mktemp -d "$PWD/.sqlc.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
out=internal/ledger/ledgerdb
config=sqlc.yaml
if [ "${2:-}" = auth ]; then
  config=sqlc.auth.yaml
  out=internal/auth/authdb
fi
cp "$config" "$tmp/sqlc.yaml"
cp -R db "$tmp/"
docker run --rm --network none --user "$(id -u):$(id -g)" -v "$tmp:/src" -w /src "$image" generate
case "$1" in
 check) diff -ru "$out" "$tmp/$out" ;;
 generate) mkdir -p "$out"; cp "$tmp/$out/"*.go "$out/" ;;
esac
