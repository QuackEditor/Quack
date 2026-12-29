#!/bin/bash
# Copy files between the runner and a BSD guest, and check every one of them.
# An emulated guest can damage data, and its tar can still report success.
#   copy.sh in GUEST          send this directory to quack-build
#   copy.sh out GUEST PATH... fetch paths from quack-build
set -euo pipefail
way=$1 guest=$2
shift 2
hashes='-type f -exec openssl dgst -sha256 -r {} + | LC_ALL=C sort'
for attempt in 1 2 3; do
    if [ "$way" = in ]; then
        want=$(eval "find . $hashes")
        # OpenBSD's root disk cannot hold the Go cache, staged binaries,
        # archive and unpacked desktop copy together. The guest is disposable.
        if [ "$guest" = openbsd ]; then
            if [ "$attempt" -gt 1 ]; then
                ssh "$guest" 'umount "$HOME/quack-build"'
            fi
            ssh "$guest" 'mkdir -p quack-build && mount_mfs -s 1536M -i 16384 swap "$HOME/quack-build"'
        else
            ssh "$guest" 'rm -rf quack-build && mkdir quack-build'
        fi
        tar czf - . | ssh "$guest" 'cd quack-build && tar xzf -' || true
        got=$(ssh "$guest" "cd quack-build && find . $hashes") || true
    else
        rm -rf "$@"
        want=$(ssh "$guest" "cd quack-build && find $* $hashes") || true
        ssh "$guest" "cd quack-build && tar cf - $*" | tar xf - || true
        got=$(eval "find $* $hashes") || true
    fi
    if [ -n "$want" ] && [ "$want" = "$got" ]; then
        echo "Copied $(wc -l <<< "$want") files $way, attempt $attempt"
        exit
    fi
    echo "::warning::Files were damaged while copying $way ($guest), attempt $attempt"
    diff <(echo "$want") <(echo "$got") | head -n 20 || true
done
echo "::error::Files were damaged on every attempt to copy $way ($guest)"
exit 1
