#!/usr/bin/env bash
# Copyright 2026 ALTESSA SOLUTIONS INC.
# Use of this source code is governed by an MIT-style license that can be
# found in the LICENSE file.

# Re-vendor rmlines-lib into internal/clib: the library sources and headers,
# its licence, and the tag they were taken at. The tests and tools of the C
# library stay behind; this module tests through its own API. A source with
# no clib_<name>.c wrapper in the package directory gets one written.
#
#   scripts/update-clib.sh ../rmlines-lib
#
# The new tree is assembled and checked beside the old one and swapped in
# whole: on any failure the previous tree and digest stay as they were.
# clib_digest.h in the package root is rewritten with the tag and a digest of
# the vendored files. TestVendoredDigest recomputes the digest from the
# committed tree, so that a hand edit or a partial update of internal/clib
# fails a test instead of shipping unnoticed.

set -euo pipefail

if [[ $# -ne 1 ]]; then
    echo "usage: $0 <path-to-rmlines-lib>" >&2
    exit 2
fi

source_dir=$(cd "$1" && pwd -P)
module_dir=$(cd "$(dirname "$0")/.." && pwd -P)
internal="$module_dir/internal"
clib="$internal/clib"

# The source and the destination must not overlap, or the copy reads what the
# swap removes.
case "$source_dir/" in "$module_dir/"*)
    echo "refusing: $source_dir lies inside $module_dir" >&2
    exit 1 ;;
esac
case "$module_dir/" in "$source_dir/"*)
    echo "refusing: $module_dir lies inside $source_dir" >&2
    exit 1 ;;
esac

if command -v sha256sum > /dev/null; then
    sha256() { sha256sum | cut -d' ' -f1; }
elif command -v shasum > /dev/null; then
    sha256() { shasum -a 256 | cut -d' ' -f1; }
else
    echo "neither sha256sum nor shasum is installed" >&2
    exit 1
fi

sources=(rm_bytes rm_crdt rm_editor rm_layer_edit rm_log rm_model rm_node_edit rm_parser rm_scene
    rm_scene_query rm_scene_split rm_session rm_stroke_edit rm_text_edit rm_support rm_writer)
headers=(editor export log parser rmlines types writer)

mkdir -p "$internal"
staging=$(mktemp -d "$internal/.clib-staging.XXXXXX")
retired="$internal/.clib-retired.$$"
digest_tmp="$module_dir/.clib_digest.h.$$"
wrappers_tmp=$(mktemp -d "$internal/.clib-wrappers.XXXXXX")
finished=false

cleanup() {
    local status=$?
    # Stopped anywhere in the swap: the previous tree goes back in place.
    if [[ $finished == false && -d "$retired" ]]; then
        if [[ -e "$clib" ]]; then
            rm -rf "$clib"
        fi
        mv "$retired" "$clib"
    fi
    rm -rf "$staging" "$digest_tmp" "$wrappers_tmp"
    exit "$status"
}
trap cleanup EXIT

mkdir -p "$staging/src" "$staging/include/rmlines"
for name in "${sources[@]}"; do
    cp "$source_dir/src/$name.c" "$staging/src/"
done
# The library splits its internals across private headers; ship all of them.
private_headers=()
for file in "$source_dir"/src/*.h; do
    private_headers+=("$(basename "$file")")
    cp "$file" "$staging/src/"
done
for name in "${headers[@]}"; do
    cp "$source_dir/include/rmlines/$name.h" "$staging/include/rmlines/"
done
cp "$source_dir/LICENSE" "$source_dir/COPYRIGHT" "$staging/"
git -C "$source_dir" describe --tags --always --dirty > "$staging/VERSION"

# Every file this module compiles or ships must be there and not empty; a
# source the library gains or loses means the wrappers change first.
expected=(VERSION LICENSE COPYRIGHT src/rm_internal.h)
for name in "${private_headers[@]}"; do expected+=("src/$name"); done
for name in "${sources[@]}"; do expected+=("src/$name.c"); done
for name in "${headers[@]}"; do expected+=("include/rmlines/$name.h"); done
for file in "${expected[@]}"; do
    if [[ ! -s "$staging/$file" ]]; then
        echo "missing or empty: $file" >&2
        exit 1
    fi
done
for file in "$source_dir"/src/*.c; do
    name=$(basename "$file" .c)
    if [[ " ${sources[*]} " != *" $name "* ]]; then
        echo "$name.c is not vendored; list it in sources" >&2
        exit 1
    fi
done

# Every vendored source needs a wrapper in the package directory; write the
# missing ones beside the staged tree and move them in with it.
new_wrappers=()
for name in "${sources[@]}"; do
    wrapper="clib_${name#rm_}.c"
    if [[ -f "$module_dir/$wrapper" ]]; then
        continue
    fi

    cat > "$wrappers_tmp/$wrapper" <<EOF
// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

// Compiles the vendored $name.c into this package: cgo builds only the C
// files of the package directory itself. The digest ties the object to the
// vendored tree; see clib_digest.h.

#include "clib_digest.h"
#include "internal/clib/src/$name.c"
EOF
    new_wrappers+=("$wrapper")
done

version=$(cat "$staging/VERSION")
digest=$(cd "$staging" && find . -type f | LC_ALL=C sort | while read -r file; do
    printf '%s %s\n' "$(sha256 < "$file")" "$file"
done | sha256)

cat > "$digest_tmp" <<EOF
// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

// Generated by scripts/update-clib.sh; do not edit.
//
// The vendored rmlines-lib, named by its tag and by a digest of every file
// under internal/clib. TestVendoredDigest recomputes the digest from the
// committed tree, so that a hand edit or a partial update of the vendored
// sources fails a test instead of shipping unnoticed.

#ifndef RMLINES_GO_CLIB_DIGEST_H
#define RMLINES_GO_CLIB_DIGEST_H

#define RMLINES_GO_CLIB_VERSION "$version"
#define RMLINES_GO_CLIB_DIGEST "$digest"

#endif
EOF

if [[ -d "$clib" ]]; then
    mv "$clib" "$retired"
fi
mv "$staging" "$clib"
mv "$digest_tmp" "$module_dir/clib_digest.h"
for wrapper in ${new_wrappers[@]+"${new_wrappers[@]}"}; do
    mv "$wrappers_tmp/$wrapper" "$module_dir/$wrapper"
done
finished=true
rm -rf "$retired"

echo "vendored rmlines-lib $version ($digest)"
for wrapper in ${new_wrappers[@]+"${new_wrappers[@]}"}; do
    echo "wrote $wrapper"
done
