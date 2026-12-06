#!/bin/bash

# Generates the golang source file and python source file of soong_docs.proto.

set -e

function die() { echo "ERROR: $1" >&2; exit 1; }

readonly error_msg="Maybe you need to run 'lunch <target> && m aprotoc blueprint_tools'?"

if ! hash aprotoc &>/dev/null; then
  die "could not find aprotoc. ${error_msg}"
fi

if ! aprotoc --go_out=paths=source_relative:. soong_docs.proto; then
  die "build failed for go. ${error_msg}"
fi
