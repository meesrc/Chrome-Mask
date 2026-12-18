#!/bin/bash
# Stage 5: compile, at low priority.
cd /home/build/cmkernel/build/src
export PATH="/home/build/bin:$PWD/third_party/llvm-build/Release+Asserts/bin:$PATH"
export DEPOT_TOOLS_WIN_TOOLCHAIN=1 GYP_MSVS_HASH_3bfcb536c8=chromemask159
R=/home/build/depot_tools/win_toolchain/vs_files

ulimit -n 1048576
mountpoint -q $R || ciopfs -o use_ino $R.ciopfs $R
date '+BUILD_START %F %T'
nice -n 15 ionice -c3 ninja -C out/Win -j 200 -k 0 "${@:-chrome}"
echo "BUILD_EXIT $? $(date '+%F %T')"
