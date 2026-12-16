#!/usr/bin/env python3
"""比对 144 原版与 151 重生成版补丁中，每段新增代码的「上文锚点」。

frame_fetch_context.cc 的教训：-F3 可以把一段代码塞进完全错误的位置，而 diff 的
新增行内容一模一样，只有上下文能暴露。锚点不一致的地方需要人工确认。
"""
import os
import re

OLD = "/home/build/cmkernel/patches/extra/chromemask.144bak"
NEW = "/home/build/regen-patches"


def anchors(path):
    """返回 {文件: [每段 + 块前的最后一行上下文]}"""
    out = {}
    cur = None
    prev_ctx = None
    in_block = False
    for ln in open(path, errors="replace"):
        if ln.startswith("+++ "):
            cur = ln[4:].split("\t")[0].strip().removeprefix("b/")
            out.setdefault(cur, [])
            prev_ctx, in_block = None, False
            continue
        if ln.startswith("@@"):
            prev_ctx, in_block = None, False
            continue
        if cur is None:
            continue
        if ln.startswith("+"):
            if not in_block:
                out[cur].append((prev_ctx or "<hunk-start>").strip())
                in_block = True
        elif ln.startswith("-"):
            in_block = False
        else:
            prev_ctx = ln[1:] if ln.startswith(" ") else ln
            in_block = False
    return out


flagged = 0
for name in sorted(os.listdir(NEW)):
    if not name.endswith(".patch"):
        continue
    o = os.path.join(OLD, name)
    if not os.path.exists(o):
        continue
    ao, an = anchors(o), anchors(os.path.join(NEW, name))
    for f in sorted(set(ao) | set(an)):
        lo, ln_ = ao.get(f, []), an.get(f, [])
        if lo == ln_:
            continue
        # 数量不同或内容不同 —— 报出来人工看
        if len(lo) != len(ln_):
            print("!! %s :: %s  锚点数量 144=%d 151=%d" % (name, f, len(lo), len(ln_)))
            flagged += 1
            continue
        for a, b in zip(lo, ln_):
            if a != b:
                print("?? %s :: %s" % (name, f))
                print("     144: %s" % a[:100])
                print("     151: %s" % b[:100])
                flagged += 1
print("---- 需人工确认的锚点差异: %d ----" % flagged)
