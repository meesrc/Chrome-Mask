#!/bin/bash
# MSVC (VS 18) + Windows SDK 10.0.28000, unpacked with the original layout
set -euo pipefail
trap 'echo "MSVC_FAILED line $LINENO"' ERR
cd /home/build
[ -d msvc-wine ] || git clone -q https://github.com/mstorsjo/msvc-wine.git
while ! command -v msiextract >/dev/null; do sleep 5; done
cd msvc-wine
python3 vsdownload.py --accept-license --list-components > ../msvc-components.txt 2>&1 || true
grep -iE "SDK\.(2[68]|28)|28000|VC\.1[0-9.]+.*x86\.x64$|ATL" ../msvc-components.txt | head -40 || true
python3 vsdownload.py --accept-license --list-packages 2>/dev/null | grep -iE "^ *win11sdk" | head || true
python3 vsdownload.py --accept-license --sdk-version 10.0.28000 --architecture x64 x86 \
  --cache /home/build/msvc-cache --dest /home/build/msvc-raw
echo MSVC_OK
