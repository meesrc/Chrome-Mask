#!/usr/bin/env python3
"""按 Chromium 自带的 chrome/tools/build/win/FILES.cfg 打包 Windows 内核。

过滤规则与 ungoogled 的 utils/filescfg.py 对齐（buildtype=official、arch 匹配 64bit、
filename 是 glob、跳过 .pdb），但**在 Linux 上交叉编译时必须额外处理两点**：

1. **大小写**。FILES.cfg 写的是 `D3DCompiler_47.dll`，构建实际产出 `d3dcompiler_47.dll`。
   Windows 上 glob 不区分大小写所以无碍，Linux 上会直接漏掉。

2. **V8 快照的文件名**。FILES.cfg 只列 `v8_context_snapshot.bin`，而我们的配置
   （use_v8_context_snapshot=false）产出的是 `snapshot_blob.bin`，两边对不上。

这两个漏掉的后果都不是"少个文件"那么温和：缺 snapshot_blob.bin 会让任何初始化 V8 的
进程 CHECK 失败，表现为**网络服务启动即崩溃并无限重启，浏览器空转**，事件日志里是
STATUS_BREAKPOINT (0x80000003) —— 看起来完全像编译问题，其实是打包漏文件。
"""
import os
import shutil
import subprocess
from pathlib import Path

SRC = Path("/home/build/cmkernel/build/src")
OUT = (SRC / "out/Win").resolve()
VER = "159.0.8154.107"
DIST = Path("/home/build/dist/chromium_%s_windows_x64" % VER)

EXCLUDED = {"mini_installer.exe", "mini_installer_exe_version.rc",
            "setup.exe", "chrome.packed.7z"}

# FILES.cfg 之外必须补进去的。缺任何一个都直接中止打包 —— 这些的缺失方式太隐蔽。
REQUIRED_EXTRA = ["%s.manifest" % VER]
# V8 快照：两种命名取其一，必须有一个
SNAPSHOT_ANY = ["snapshot_blob.bin", "v8_context_snapshot.bin"]
# 打包完的兜底校验
MUST_EXIST = ["chrome.exe", "chrome.dll", "chrome_elf.dll", "resources.pak",
              "chrome_100_percent.pak", "icudtl.dat", "%s.manifest" % VER]

# 大小写不敏感索引：相对路径小写 -> 实际路径
index = {}
for p in OUT.rglob("*"):
    if p.is_file():
        index[str(p.relative_to(OUT)).lower().replace("\\", "/")] = p

ns = {"__builtins__": None}
exec((SRC / "chrome/tools/build/win/FILES.cfg").read_text(), ns)

shutil.rmtree(DIST, ignore_errors=True)
DIST.mkdir(parents=True)


def take(rel_lower, as_name=None):
    src = index.get(rel_lower)
    if src is None:
        return False
    rel = as_name or str(src.relative_to(OUT)).replace("\\", "/")
    dst = DIST / rel
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(src, dst)
    return True


copied = 0
for spec in ns["FILES"]:
    if "official" not in spec["buildtype"]:
        continue
    if "arch" in spec and "64bit" not in spec["arch"]:
        continue
    pattern = spec["filename"].lower()
    # glob 在小写索引上做，等效于大小写不敏感匹配
    import fnmatch
    for rel in fnmatch.filter(index.keys(), pattern):
        if os.path.basename(rel) in EXCLUDED:
            continue
        if rel.endswith(".pdb"):
            continue
        if take(rel):
            copied += 1

for extra in REQUIRED_EXTRA:
    if take(extra.lower()):
        copied += 1
        print("补入 %s" % extra)
    else:
        raise SystemExit("!! 必需文件缺失: %s" % extra)

got_snapshot = [s for s in SNAPSHOT_ANY if take(s.lower())]
if not got_snapshot:
    raise SystemExit("!! V8 快照缺失（%s 均不存在），装出来的浏览器会在网络服务处崩溃"
                     % " / ".join(SNAPSHOT_ANY))
copied += len(got_snapshot)
print("V8 快照: %s" % ", ".join(got_snapshot))

missing = [m for m in MUST_EXIST if not (DIST / m).exists()]
if missing:
    raise SystemExit("!! 兜底校验失败，缺: %s" % ", ".join(missing))

print("复制 %d 项" % copied)
print(subprocess.run(["du", "-sh", str(DIST)], capture_output=True, text=True).stdout.strip())
print("locales: %d 个文件" % len(list((DIST / "locales").glob("*"))))
print("残留 .pdb=%d  .info=%d" % (len(list(DIST.rglob("*.pdb"))), len(list(DIST.rglob("*.info")))))

zp = DIST.parent / (DIST.name + ".zip")
if zp.exists():
    zp.unlink()
subprocess.run(["zip", "-rq", str(zp), DIST.name], cwd=str(DIST.parent), check=True)

# 压缩包根目录再放两个文件，和 chrome-mask-data/chromium-kernel/ 的目录约定一致：
#   capabilities.txt  声明这份内核多出的能力（屏幕伪装、设备内存）。应用按它决定下发哪些参数，
#                     没有它就按上游发行版对待 —— 从「下载地址」装的内核只有包里带着才拿得到。
#   version.txt       读不到可执行文件版本时的兜底。
# 模板在本脚本同目录的 capabilities.txt，随脚本一起传到服务器。
caps = Path(__file__).resolve().parent / "capabilities.txt"
if not caps.exists():
    raise SystemExit("!! 缺 capabilities.txt（应与本脚本放在同一目录）")
shutil.copy2(caps, DIST.parent / "capabilities.txt")
(DIST.parent / "version.txt").write_text(VER + "\n")
subprocess.run(["zip", "-q", str(zp), "capabilities.txt", "version.txt"], cwd=str(DIST.parent), check=True)
print("zip: %s" % subprocess.run(["du", "-h", str(zp)], capture_output=True, text=True).stdout.strip())
