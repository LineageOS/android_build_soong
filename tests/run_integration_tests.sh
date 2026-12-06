#!/bin/bash -eu

set -o pipefail

TOP="$(readlink -f "$(dirname "$0")"/../../..)"
export TOP

UNAME="$(uname)"
case "$UNAME" in
Linux)
    OS='linux'
    ;;
Darwin)
    OS='darwin'
    ;;
*)
    exit 1
    ;;
esac

if [ -x "$TOP/prebuilts/go/$OS-x86/bin/go" ]; then
    GO="$TOP/prebuilts/go/$OS-x86/bin/go"
    export GOROOT="$TOP/prebuilts/go/$OS-x86"
else
    GO="go"
fi

# go run requires the cwd to be in the folder with the go.mod file
cd $(dirname "$0")

"$GO" run "$TOP/build/soong/tests" "$@"
