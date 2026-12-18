#!/usr/bin/env python3
"""应用 ungoogled-chromium-windows 平台补丁，然后修正交叉编译必需的两处。

⚠ 逐个应用而不是走 patches.py：`windows-fix-building-with-rust.patch` 是给自建 Rust
工具链用的（我们用官方预编译版），必定失败；而 patches.py 遇错即停，会连累排在它
后面的 windows-fix-remove-unused-preferences-fields.patch —— 那个是必需的，缺了会在
configuration_policy_handler_list_factory.cc 报 kBoundSessionCredentialsEnabled 未定义。
"""
import os
import re
import subprocess

SRC = "/home/build/cmkernel/build/src"
PDIR = "/home/build/ugc-windows/patches"

# 明确跳过：只对自建 Rust 工具链有意义
SKIP = {"windows-fix-building-with-rust.patch",
        # renames the bootstrap target to gn.exe; we bootstrap gn on Linux
        "windows-fix-building-gn.patch"}

series = [ln.strip() for ln in open(os.path.join(PDIR, "series"))
          if ln.strip() and not ln.startswith("#")]

applied, failed, skipped = [], [], []
for rel in series:
    name = os.path.basename(rel)
    if name in SKIP:
        skipped.append(name)
        continue
    # the TypeScript compiler we run is the Linux one
    text = open(os.path.join(PDIR, rel), encoding="utf8", newline="").read().replace(
        "third_party/typescript/windows-amd64/", "third_party/typescript/linux-amd64/")
    r = subprocess.run(["patch", "-p1", "--forward", "-F3", "--ignore-whitespace",
                        "--no-backup-if-mismatch"], input=text,
                       cwd=SRC, capture_output=True, text=True)
    if "fuzz" in r.stdout:
        print("FUZZ " + name + "\n" + r.stdout)
    if "FAILED" in r.stdout or r.returncode != 0:
        failed.append((name, [l for l in r.stdout.splitlines()
                              if "FAILED" in l or "Hunk" in l][:4]))
    else:
        applied.append(name)

print("=== applied: %d ===" % len(applied))
print("=== skipped (deliberate): %s ===" % ", ".join(skipped))
print("=== failed: %d ===" % len(failed))
for n, lines in failed:
    print("  " + n)
    for l in lines:
        print("      " + l)

# ---- 交叉编译修正 1：rc 转发 -------------------------------------------------
# windows-disable-rcpy.patch 把 151 上游的「无条件转发 rc.py」改回了
# 「非 Windows 就 raise」。交叉编译必须走 rc.py（它驱动 build/toolchain/win/rc/linux64/rc
# 这个原生二进制）。此处强制改回，与上游 151 的行为一致。
p = os.path.join(SRC, "build/toolchain/win/tool_wrapper.py")
s = open(p).read()
m = re.search(r"  def ExecRcWrapper\(self, arch, \*args\):\n(?:.*?\n)*?\n  def ", s)
assert m, "ExecRcWrapper 未找到"
body = s[m.start():m.end() - len("\n  def ")]
if "raise RuntimeError" in body:
    new = ('  def ExecRcWrapper(self, arch, *args):\n'
           '    """Converts .rc files to .res files."""\n'
           '    env = self._GetEnv(arch)\n'
           '    args = list(args)\n'
           '    rcpy_args = args[:]\n'
           "    rcpy_args[0:1] = [sys.executable, os.path.join(BASE_DIR, 'rc', 'rc.py')]\n"
           "    rcpy_args.append('/showIncludes')\n"
           '    return subprocess.call(rcpy_args, env=env)\n')
    s = s[:m.start()] + new + s[m.end() - len("\n  def "):]
    open(p, "w").write(s)
    print("=== rc 转发已修正（改回 rc.py）===")
else:
    print("=== rc 转发无需修正 ===")

print(subprocess.run(["grep", "-n", "-A", "8", "def ExecRcWrapper", p],
                     capture_output=True, text=True).stdout)
