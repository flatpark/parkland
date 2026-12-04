#!/bin/sh
# Collects the --dump output make shots renders, into $1:
#   host/     this machine's apps, read-only, through the nogui binary
#             (make build); nothing is written anywhere but $1
#   fixture/  the isolated installations of internal/core's tests, which
#             have apps with FlatPark suggestions and a flatpark-spawn
#             panel, left-over data and runtimes (TestFixtureDumps)
#   gdeny/    a fixture whose global override denies x11 and the network,
#             and the question before denying wayland (TestGlobalDenyDumps)
# Pages are dumped with their Disk tab measured (reading only).
set -eu
out=$1
bin=${BIN:-dist/org.flatpark.Parkland-nogui}
rm -rf "$out"
mkdir -p "$out/host" "$out/fixture" "$out/gdeny"
"$bin" --dump > "$out/host/list.json"
for id in $(jq -r '.apps[].id' "$out/host/list.json" | sort -u) global; do
    "$bin" --dump --app "$id" > "$out/host/page.json"
    key=$(jq -r '.app.key' "$out/host/page.json" | tr / _)
    mv "$out/host/page.json" "$out/host/$key.json"
done
FPM_DUMP_DIR="$(cd "$out/fixture" && pwd)" CGO_ENABLED=0 FPM_SKIP_HOST=1 \
    ${GO:-go} test -tags nogui -count=1 -run TestFixtureDumps ./internal/core/ >/dev/null
FPM_DUMP_DIR_GDENY="$(cd "$out/gdeny" && pwd)" CGO_ENABLED=0 FPM_SKIP_HOST=1 \
    ${GO:-go} test -tags nogui -count=1 -run TestGlobalDenyDumps ./internal/core/ >/dev/null
echo "dumps: $(ls "$out/host" | wc -l) host pages, $(ls "$out/fixture" | wc -l) fixture pages"
