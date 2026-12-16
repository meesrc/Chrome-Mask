#!/bin/bash
# 为 Chromium 151 树补齐 lite 包剪掉的构建依赖。
# 域名替换把工具链下载地址也改成了 .qjz9zk（不可达），逐个改回真实域名。
set -x
cd /home/build/cmkernel/build/src || exit 1
export CDS_CLANG_BUCKET_OVERRIDE="https://commondatastorage.googleapis.com/chromium-browser-clang"

echo "=== 1) clang ==="
python3 tools/clang/scripts/update.py || exit 1

echo "=== 2) rust ==="
sed -i 's|9oo91eapis\.qjz9zk|googleapis.com|g' tools/rust/update_rust.py
python3 tools/rust/update_rust.py || exit 1

echo "=== 3) sysroot ==="
sed -i 's|9oo91eapis\.qjz9zk|googleapis.com|g' build/linux/sysroot_scripts/install-sysroot.py
python3 build/linux/sysroot_scripts/install-sysroot.py --arch=amd64 || exit 1

echo "=== 4) node v24.12.0 ==="
rm -rf /tmp/nodedl && mkdir -p /tmp/nodedl
curl -sL https://nodejs.org/dist/v24.12.0/node-v24.12.0-linux-x64.tar.gz | tar xz -C /tmp/nodedl || exit 1
mkdir -p third_party/node/linux
rm -rf third_party/node/linux/node-linux-x64
mv /tmp/nodedl/node-v24.12.0-linux-x64 third_party/node/linux/node-linux-x64 || exit 1

echo "=== 5) esbuild ==="
rm -rf /tmp/esb && mkdir -p /tmp/esb
curl -sL https://registry.npmjs.org/@esbuild/linux-x64/-/linux-x64-0.25.1.tgz | tar xz -C /tmp/esb || exit 1
mkdir -p third_party/devtools-frontend/src/third_party/esbuild
install -m755 /tmp/esb/package/bin/esbuild \
  third_party/devtools-frontend/src/third_party/esbuild/esbuild || exit 1

echo "=== ALL_DEPS_OK ==="
