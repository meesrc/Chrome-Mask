#!/usr/bin/env python3
"""按 series 顺序在纯净 151 树上逐个应用补丁并取 diff，重新生成带正确上下文的补丁集。

HANDFIXED 列出的文件用 /home/build/rebased-files 里的最终版覆盖 —— 这些地方 144 的
hunk 在 151 上要么对不上（上下文漂移），要么被 -F3 放到了错误位置（frame_fetch_context
被塞进了函数实参中间），要么撞上 151 的 API 改名（String::FromUTF8 → FromUtf8）。
每个文件只被一个补丁触碰，所以在序列中途覆盖是安全的。
"""
import os
import shutil
import subprocess

SRC = "/home/build/pristine/build/src"
OLD = "/home/build/cmkernel/patches/extra/chromemask.144bak"
NEW = "/home/build/regen-patches"
FIXED = "/home/build/rebased-files"

ORDER = ["000", "001", "002", "003", "005", "006", "009", "010", "011", "012",
         "013", "014", "015", "016", "018", "019", "020", "023", "022", "024", "025"]

HANDFIXED = {
    "001": ["v8/src/inspector/v8-runtime-agent-impl.cc"],
    "002": ["components/embedder_support/user_agent_utils.cc",
            "third_party/blink/common/user_agent/user_agent_metadata.cc",
            "third_party/blink/renderer/core/loader/frame_fetch_context.cc"],
    "006": ["third_party/blink/renderer/platform/fonts/font_cache.cc"],
    "012": ["third_party/blink/renderer/platform/graphics/static_bitmap_image.cc"],
    "015": ["third_party/blink/renderer/modules/canvas/canvas2d/base_rendering_context_2d.cc"],
    "018": ["third_party/blink/renderer/core/timezone/timezone_controller.cc"],
    "025": ["chrome/browser/ui/toolbar/app_menu_model.cc"],
}


def touched(patch_file):
    out = []
    for ln in open(patch_file, errors="replace"):
        if ln.startswith("+++ "):
            p = ln[4:].split("\t")[0].strip()
            if p.startswith("b/"):
                p = p[2:]
            if p != "/dev/null":
                out.append(p)
    return out


os.makedirs(NEW, exist_ok=True)
for f in os.listdir(NEW):
    if f.endswith(".patch"):
        os.remove(os.path.join(NEW, f))
shutil.rmtree("/tmp/snap", ignore_errors=True)

for num in ORDER:
    name = [f for f in os.listdir(OLD) if f.startswith(num + "-")][0]
    src_patch = os.path.join(OLD, name)
    files = touched(src_patch)

    snap = "/tmp/snap/" + num
    for f in files:
        os.makedirs(os.path.join(snap, os.path.dirname(f)), exist_ok=True)
        full = os.path.join(SRC, f)
        if os.path.exists(full):
            shutil.copy2(full, os.path.join(snap, f))
        else:
            open(os.path.join(snap, f), "w").close()

    subprocess.run(["patch", "-p1", "--forward", "-F3", "--no-backup-if-mismatch",
                    "-i", src_patch], cwd=SRC,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    for f in HANDFIXED.get(num, []):
        shutil.copy2(os.path.join(FIXED, f), os.path.join(SRC, f))

    subprocess.run("find . -name '*.rej' -delete -o -name '*.orig' -delete",
                   cwd=SRC, shell=True)

    chunks = []
    for f in files:
        r = subprocess.run(["diff", "-u", "--label", "a/" + f, "--label", "b/" + f,
                            os.path.join(snap, f), os.path.join(SRC, f)],
                           capture_output=True, text=True)
        if r.stdout.strip():
            chunks.append(r.stdout)
    if not chunks:
        print("EMPTY  %s" % name)
        continue
    open(os.path.join(NEW, name), "w").write("".join(chunks))
    print("OK     %-46s files=%d" % (name, len(chunks)))

print("done")
