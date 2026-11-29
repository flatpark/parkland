#!/bin/sh
# Collects the --dump output make shots renders, into $1:
#   host/     this machine's apps, read-only, through the nogui binary
#             (make build); nothing is written anywhere but $1
#   fixture/  the isolated installations of internal/core's tests, which
#             have an app with a flatpark-spawn panel
set -eu
out=$1
bin=${BIN:-dist/org.flatpark.Manager-nogui}
rm -rf "$out"
mkdir -p "$out/host" "$out/fixture"
"$bin" --dump > "$out/host/list.json"
for id in $(jq -r '.apps[].id' "$out/host/list.json" | sort -u) global; do
    "$bin" --dump --app "$id" > "$out/host/page.json"
    key=$(jq -r '.app.key' "$out/host/page.json" | tr / _)
    mv "$out/host/page.json" "$out/host/$key.json"
done
FPM_DUMP_DIR="$(cd "$out/fixture" && pwd)" CGO_ENABLED=0 FPM_SKIP_HOST=1 \
    ${GO:-go} test -tags nogui -count=1 -run TestSpawnPanel ./internal/core/ >/dev/null
echo "dumps: $(ls "$out/host" | wc -l) host pages, $(ls "$out/fixture" | wc -l) fixture pages"
