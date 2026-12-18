#!/bin/sh
set -eu
export GOBIN="$PWD/bin/proto"
export PATH="$GOBIN:$PATH"
tool() {
  if ! go version -m "$GOBIN/$1" 2>/dev/null | grep -F "$(printf 'mod\t%s\t%s' "$2" "$3")" >/dev/null; then
    go install "$4@$3"
  fi
}
tool buf github.com/bufbuild/buf v1.76.0 github.com/bufbuild/buf/cmd/buf
tool protoc-gen-go google.golang.org/protobuf v1.36.12 google.golang.org/protobuf/cmd/protoc-gen-go
tool protoc-gen-go-grpc google.golang.org/grpc/cmd/protoc-gen-go-grpc v1.6.2 google.golang.org/grpc/cmd/protoc-gen-go-grpc
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
case "$1" in
  lint) buf format api/proto --diff --exit-code; buf lint ;;
  breaking)
    buf breaking --against api/baseline/v1.binpb
    cp -R api/proto "$tmp/proto"
    sed 's/int64 amount_minor/string amount_minor/' api/proto/payzappgo/common/v1/common.proto > "$tmp/proto/payzappgo/common/v1/common.proto"
    if buf breaking "$tmp/proto" --against api/baseline/v1.binpb >"$tmp/report" 2>&1; then exit 1; fi
    grep -i 'amount_minor.*type' "$tmp/report" && echo 'Confirmed incompatible change rejection'
    grep -qi 'amount_minor.*type' "$tmp/report" ;;
  generate|check)
    buf generate -o "$tmp"
    if test "$1" = check; then
      diff -ru api/gen/go "$tmp/api/gen/go"
    else
      mkdir -p api/gen/go
      rsync -a --delete "$tmp/api/gen/go/" api/gen/go/
    fi ;;
  *) exit 2 ;;
esac
