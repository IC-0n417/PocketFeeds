#!/bin/sh
set -u

appdir=/mnt/SDCARD/App/PocketFeeds
sysdir=/mnt/SDCARD/.tmp_update
lockdir=/tmp/pocketfeeds.lock
logfile="$appdir/pocketfeeds.log"

if ! mkdir "$lockdir" 2>/dev/null; then
    exit 0
fi

cleanup() {
    status=$?
    trap - 0 1 2 15
    rm -rf "$lockdir"
    rm -f /tmp/stay_awake
    exit "$status"
}

trap cleanup 0
trap 'exit 130' 1 2 15

umask 077
export LD_LIBRARY_PATH="$sysdir/lib:$sysdir/lib/parasyte:${LD_LIBRARY_PATH:-}"
export SSL_CERT_FILE="$appdir/cacert.pem"
export GODEBUG=tlsmlkem=0,tlssecpmlkem=0
touch /tmp/stay_awake

if [ -f "$logfile" ]; then
    logsize=$(wc -c < "$logfile" 2>/dev/null)
    case "$logsize" in
        ''|*[!0-9]*) logsize=0 ;;
    esac
    if [ "$logsize" -gt 131072 ]; then
        mv "$logfile" "$logfile.1"
    fi
fi

"$appdir/pocketfeeds" >> "$logfile" 2>&1
