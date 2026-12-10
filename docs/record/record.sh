#!/bin/bash
# Re-records docs/screenshot.png and docs/demo.gif from `basecamper --demo`,
# in a real kitty terminal inside a container. Needs Docker.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$here"/{kitty.conf,demo.toml,lib.sh,shot.sh,video.sh} "$work"/
(cd "$repo" && CGO_ENABLED=0 go build -o "$work/basecamper" ./cmd/basecamper)
docker build -q -t basecamper-record "$here"
docker run --rm -v "$work":/work basecamper-record /work/shot.sh
docker run --rm -v "$work":/work basecamper-record /work/video.sh
cp "$work/screenshot.png" "$work/demo.gif" "$repo/docs/"
echo "wrote docs/screenshot.png and docs/demo.gif"
