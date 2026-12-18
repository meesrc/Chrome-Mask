#!/bin/bash
# Stage 3: case-insensitive MSVC/SDK tree + the json files Chromium reads.
set -euo pipefail
trap 'echo "S3_FAILED line $LINENO"' ERR
cd /home/build
R=/home/build/depot_tools/win_toolchain/vs_files
H=chromemask159
mkdir -p $R $R.ciopfs
mountpoint -q $R || ciopfs -o use_ino $R.ciopfs $R
D=$R/$H
if [ ! -e "$D/.ok" ]; then
  mkdir -p "$D"
  rsync -r "msvc-raw/VC" "msvc-raw/DIA SDK" "$D/"
  mkdir -p "$D/Windows Kits/10"
  for d in Include Lib bin Redist; do rsync -r "msvc-raw/Windows Kits/10/$d" "$D/Windows Kits/10/"; done
  mkdir -p "$D/Windows Kits/10/Debuggers/x64"
  cp dbg-x64/*.dll "$D/Windows Kits/10/Debuggers/x64/"
  touch "$D/.ok"
fi
python3 - "$D" <<'E'
import json, os, sys
root = sys.argv[1]
VC = '14.52.37025'; SDK = '10.0.28000.0'
vc = ['VC', 'Tools', 'MSVC', VC]; kit = ['Windows Kits', '10']
inc = [vc + ['include'], vc + ['atlmfc', 'include']] + [kit + ['Include', SDK, d] for d in ('um', 'shared', 'winrt', 'ucrt')]
os.makedirs(os.path.join(root, *kit, 'bin'), exist_ok=True)
for cpu in ('x64', 'x86'):
    env = {
        'VSINSTALLDIR': [['.', '']],
        'VCINSTALLDIR': [['.', 'VC', '']],
        'INCLUDE': inc,
        'PATH': [kit + ['bin', SDK, 'x64'], vc + ['bin', 'Hostx64', cpu], vc + ['bin', 'Hostx64', 'x64']],
        'LIB': [vc + ['lib', cpu], vc + ['atlmfc', 'lib', cpu], kit + ['Lib', SDK, 'um', cpu], kit + ['Lib', SDK, 'ucrt', cpu]],
        'LIBPATH': [vc + ['lib', cpu], vc + ['atlmfc', 'lib', cpu]],
    }
    for k in ('INCLUDE', 'LIB', 'PATH'):
        for e in env[k]:
            assert os.path.isdir(os.path.join(root, *e)), e
    json.dump({'env': env}, open(os.path.join(root, *kit, 'bin', 'SetEnv.%s.json' % cpu), 'w'), indent=1)
crt = [os.path.join(root, 'VC', 'Redist', 'MSVC', VC, a, 'Microsoft.VC145.CRT') for a in ('x64', 'x86')]
assert all(map(os.path.isdir, crt)), crt
json.dump({'path': root, 'version': '2026', 'win_sdk': os.path.join(root, *kit), 'wdk': os.path.join(root, 'wdk'),
           'runtime_dirs': crt + ['Arm64Unused']},
          open('/home/build/cmkernel/build/src/build/win_toolchain.json', 'w'), indent=1)
E
ls "$D/vc/tools/msvc" > /dev/null   # proves the mount ignores case
echo S3_OK
