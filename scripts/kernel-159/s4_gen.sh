#!/bin/bash
# Stage 4: bootstrap gn, write args, gn gen for the Windows target
set -euo pipefail
trap 'echo "S4_FAILED line $LINENO"' ERR
cd /home/build/cmkernel/build/src
export PATH="/home/build/bin:$PWD/third_party/llvm-build/Release+Asserts/bin:$PATH"
export DEPOT_TOOLS_WIN_TOOLCHAIN=1 GYP_MSVS_HASH_3bfcb536c8=chromemask159
[ -x out/gn ] || CXX=clang++ CXXFLAGS="-Wno-deprecated-declarations -Wno-error" AR=llvm-ar LDFLAGS=-fuse-ld=lld python3 tools/gn/bootstrap/bootstrap.py --skip-generate-buildfiles -j64 -o "$PWD/out/gn"
mkdir -p out/Win
cp ../../flags.gn out/Win/args.gn
cat >> out/Win/args.gn <<'A'

target_os="win"
target_cpu="x64"
is_debug=false
symbol_level=0
blink_symbol_level=0
v8_symbol_level=0
rust_sysroot_absolute=""
enable_precompiled_headers=false
use_sysroot=true
is_clang=true
is_component_build=false
enable_rust=true
proprietary_codecs=true
ffmpeg_branding="Chrome"
enable_mse_mpeg2ts_stream_parser=true
dcheck_always_on=false
A
cat out/Win/args.gn
out/gn gen out/Win --fail-on-unused-args
echo S4_OK
