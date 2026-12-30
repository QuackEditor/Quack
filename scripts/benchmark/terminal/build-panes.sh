#!/bin/sh
# Build the comparison in a temporary module using Quack's actual helper.
set -eu
cd "$(dirname "$0")/../../.."
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cp go.mod "$dir/panes.mod"
cp go.sum "$dir/panes.sum"
go mod edit -modfile="$dir/panes.mod" -require=go.mitchellh.com/libghostty@v0.0.0-20261210190507-cb560b30038f
go mod download -modfile="$dir/panes.mod" go.mitchellh.com/libghostty
python3 - "$PWD" >"$dir/overlay.json" <<'PY'
import json, sys
root = sys.argv[1]
print(json.dumps({"Replace": {root+"/cmd/quack-term/panes_test.go": root+"/scripts/benchmark/terminal/panes_test.go"}}))
PY
go test -c -tags=ghostbench -modfile="$dir/panes.mod" -overlay="$dir/overlay.json" -o "${1:-/tmp/quack-panes}" ./cmd/quack-term
