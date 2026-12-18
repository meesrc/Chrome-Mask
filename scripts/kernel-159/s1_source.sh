#!/bin/bash
# Stage 1: packages, sources, patches for 159.0.8154.107
set -euo pipefail
trap 'echo "S1_FAILED line $LINENO"' ERR
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 NEEDRESTART_MODE=l
cd /home/build
VER=159.0.8154.107
UGC_COMMIT=bbad106a0920bbc2861c3196b60f7442200e85d9

apt-get update -q || true
apt-get install -y -q --no-install-recommends ninja-build gperf ciopfs msitools cabextract \
  zip unzip xz-utils patch pkg-config build-essential python3-httplib2 python3-six bison flex

mkdir -p cm159 && tar xzf cm159.tar.gz -C cm159
[ -d cmkernel/.git ] || git clone -q https://github.com/Ahrotahn/ungoogled-chromium.git cmkernel
cd cmkernel
git checkout -q $UGC_COMMIT
grep -H . chromium_version.txt revision.txt
[ "$(cat chromium_version.txt)" = "$VER" ]

mkdir -p build/download_cache
python3 utils/downloads.py retrieve -c build/download_cache -i downloads.ini
if [ ! -e build/.patched ]; then
  rm -rf build/src build/domsubcache.tar.gz
  python3 utils/downloads.py unpack -c build/download_cache -i downloads.ini -- build/src
  python3 utils/prune_binaries.py build/src pruning.list || echo "PRUNE_NONZERO"
  mkdir -p patches/extra/chromemask
  cp ../cm159/kernel-patches/159/*.patch patches/extra/chromemask/
  git checkout -q patches/series
  echo "--- our series"; cat ../cm159/kernel-patches/159/series
  tail -c1 patches/series | read -r _ || echo >> patches/series
  cat ../cm159/kernel-patches/159/series >> patches/series
  python3 utils/patches.py apply build/src patches
  python3 utils/domain_substitution.py apply -r domain_regex.list -f domain_substitution.list \
    -c build/domsubcache.tar.gz build/src
  touch build/.patched
fi
echo S1_OK
