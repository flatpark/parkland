#!/bin/sh
# Entry point in the parkland-shots container: a virtual X server, then
# shoot.py. Not xvfb-run: it waits for Xvfb's ready signal, which never
# arrives when it runs as the container's first process.
set -eu
Xvfb :99 -screen 0 1400x1000x24 -nolisten tcp >/tmp/xvfb.log 2>&1 &
xvfb=$!
trap 'kill $xvfb 2>/dev/null || true' EXIT
i=0
until [ -e /tmp/.X11-unix/X99 ]; do
    i=$((i + 1))
    [ $i -lt 100 ] || { echo "Xvfb did not start:" >&2; cat /tmp/xvfb.log >&2; exit 1; }
    sleep 0.1
done
DISPLAY=:99 python3 -u "$(dirname "$0")/shoot.py" "$@"
