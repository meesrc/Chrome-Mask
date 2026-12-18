#!/bin/bash
# Stage 2: toolchains and the dependencies the lite tarball / pruning removed.
set -euo pipefail
trap 'echo "S2_FAILED line $LINENO"' ERR
cd /home/build/cmkernel/build/src
VER=159.0.8154.107
G=https://commondatastorage.googleapis.com
export CDS_CLANG_BUCKET_OVERRIDE="$G/chromium-browser-clang"
CR=https://raw.githubusercontent.com/chromium/chromium/$VER
T=/home/build/dl; mkdir -p $T

echo "== clang"; python3 tools/clang/scripts/update.py
echo "== rust"
sed -i 's|9oo91eapis\.qjz9zk|googleapis.com|g' tools/rust/update_rust.py build/linux/sysroot_scripts/install-sysroot.py
python3 tools/rust/update_rust.py
echo "== sysroot"; python3 build/linux/sysroot_scripts/install-sysroot.py --arch=amd64
echo "== clang win runtime"
python3 -c "import sys; sys.path.insert(0,'tools/clang/scripts'); import update; update.DownloadAndUnpackClangWinRuntime('third_party/llvm-build/Release+Asserts')"
echo "== rust windows std"
RV=$(python3 - <<'E'
import sys; sys.path[:0]=['tools/rust','tools/clang/scripts']
import update_rust as u
print(u.GetRustClangRevision() if hasattr(u,'GetRustClangRevision') else '%s-%s-%s'%(u.RUST_REVISION,u.RUST_SUB_REVISION,__import__('update').CLANG_REVISION))
E
)
echo "rust package $RV"
curl -sfL -o $T/rustwin.tar.xz "$G/chromium-browser-clang/Win/rust-toolchain-$RV.tar.xz"
rm -rf $T/rustwin; mkdir -p $T/rustwin; tar xJf $T/rustwin.tar.xz -C $T/rustwin
cp -a $T/rustwin/lib/rustlib/x86_64-pc-windows-msvc third_party/rust-toolchain/lib/rustlib/

echo "== node"
curl -sfL https://nodejs.org/dist/v24.12.0/node-v24.12.0-linux-x64.tar.gz | tar xz -C $T
rm -rf third_party/node/linux/node-linux-x64; mkdir -p third_party/node/linux
cp -a $T/node-v24.12.0-linux-x64 third_party/node/linux/node-linux-x64
echo "== esbuild"
curl -sfL https://registry.npmjs.org/@esbuild/linux-x64/-/linux-x64-0.28.2.tgz | tar xz -C $T
mkdir -p third_party/devtools-frontend/src/third_party/esbuild
install -m755 $T/package/bin/esbuild third_party/devtools-frontend/src/third_party/esbuild/esbuild
echo "== typescript"
rm -rf $T/ts; mkdir -p $T/ts
curl -sfL https://github.com/microsoft/TypeScript/releases/download/v7.0.2/typescript-linux-x64.tgz | tar xz -C $T/ts
mkdir -p third_party/typescript/linux-amd64/src
cp -a $T/ts/package/. third_party/typescript/linux-amd64/src/
echo "== go"
curl -sfL https://go.dev/dl/go1.25.0.linux-amd64.tar.gz | tar xz -C $T
rm -rf third_party/dawn/tools/golang/linux-amd64; mkdir -p third_party/dawn/tools/golang
cp -a $T/go third_party/dawn/tools/golang/linux-amd64
echo "== gperf"
mkdir -p third_party/gperf/cipd/bin; ln -sf /usr/bin/gperf third_party/gperf/cipd/bin/gperf

gitdep() { # url commit dest
  rm -rf "$3"; git clone -q "$1" "$3"; git -C "$3" checkout -q "$2"; }
echo "== header repos"
gitdep https://github.com/microsoft/DirectX-Headers.git 07b94cba474be6cdfd934febdbd0b21ca0524187 third_party/microsoft_dxheaders/src
gitdep https://github.com/microsoft/webauthn.git ef82c157125a0490e05f6ea82a7adb1b8e1bad08 third_party/microsoft_webauthn/src
gitdep https://github.com/microsoft/multimedia-redirection.git 8b1d8893d126547309f1bab8d8232418aa7c7109 third_party/microsoft_multimedia_redirection/src

echo "== win_build_output"
curl -sfL -o $T/wbo.tar.gz "https://chromium.googlesource.com/chromium/src/+archive/refs/tags/$VER/third_party/win_build_output.tar.gz"
mkdir -p third_party/win_build_output; tar xzf $T/wbo.tar.gz -C third_party/win_build_output
echo "== rc"
SHA=$(curl -sfL $CR/build/toolchain/win/rc/linux64/rc.sha1)
mkdir -p build/toolchain/win/rc/linux64
curl -sfL -o build/toolchain/win/rc/linux64/rc "$G/chromium-browser-clang/rc/$SHA"
echo "$SHA  build/toolchain/win/rc/linux64/rc" | sha1sum -c
chmod +x build/toolchain/win/rc/linux64/rc
sed -i 's/^generate_location_tags = true/generate_location_tags = false/' build/config/gclient_args.gni
echo S2_OK
