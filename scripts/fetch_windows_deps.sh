#!/bin/bash
# Chromium 151 Windows 交叉编译的专属依赖。版本号全部取自 151 树自身的 DEPS /
# update_rust.py / update.py，不要沿用 144 的值。
set -e
set -x
cd /home/build/cmkernel/build/src

CHROMIUM_VER=151.0.7922.71
DXHEADERS=62c23d5ec700659453c6fe89d296554b2a5e7edc
WEBAUTHN=ef82c157125a0490e05f6ea82a7adb1b8e1bad08
RUST_FULL=b998449636a48e2c4a362809085b600a0174e1f2-2-llvmorg-23-init-19482-g53d18800

echo "=== 1) DirectX 头文件 ==="
if [ ! -d third_party/microsoft_dxheaders/src/.git ]; then
  rm -rf third_party/microsoft_dxheaders/src
  git clone -q https://github.com/microsoft/DirectX-Headers.git third_party/microsoft_dxheaders/src
fi
git -C third_party/microsoft_dxheaders/src checkout -q $DXHEADERS

echo "=== 2) WebAuthn 头文件 ==="
if [ ! -d third_party/microsoft_webauthn/src/.git ]; then
  rm -rf third_party/microsoft_webauthn/src
  git clone -q https://chromium.googlesource.com/external/github.com/microsoft/webauthn.git \
      third_party/microsoft_webauthn/src
fi
git -C third_party/microsoft_webauthn/src checkout -q $WEBAUTHN

echo "=== 3) MIDL 预生成产物（pruning.list 删掉了，交叉编译无法现场生成）==="
curl -sfL -o /tmp/wbo.tar.gz \
  "https://chromium.googlesource.com/chromium/src/+archive/refs/tags/${CHROMIUM_VER}/third_party/win_build_output.tar.gz"
mkdir -p third_party/win_build_output
tar xzf /tmp/wbo.tar.gz -C third_party/win_build_output
ls third_party/win_build_output/

echo "=== 4) Windows 目标的 Rust 标准库 ==="
rm -rf /tmp/rustwin && mkdir -p /tmp/rustwin
curl -sfL "https://commondatastorage.googleapis.com/chromium-browser-clang/Win/rust-toolchain-${RUST_FULL}.tar.xz" \
  | tar xJ -C /tmp/rustwin
cp -a /tmp/rustwin/lib/rustlib/x86_64-pc-windows-msvc third_party/rust-toolchain/lib/rustlib/
ls third_party/rust-toolchain/lib/rustlib/

echo "=== 5) clang 的 Windows 运行时库（clang_rt.builtins-x86_64.lib）==="
export CDS_CLANG_BUCKET_OVERRIDE="https://commondatastorage.googleapis.com/chromium-browser-clang"
python3 -c "import sys; sys.path.insert(0,'tools/clang/scripts'); import update; \
  update.DownloadAndUnpackClangWinRuntime('third_party/llvm-build/Release+Asserts')"

echo "=== WINDEPS_OK ==="
