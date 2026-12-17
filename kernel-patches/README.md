# patches/extra/chromemask —— Chrome-Mask 指纹补丁集

基座是**官方 [ungoogled-chromium](https://github.com/ungoogled-software/ungoogled-chromium)
`151.0.7922.71-1`**（BSD 3-Clause，版权见 `licenses/ungoogled-chromium.txt`）。

> **2026-12-17：补丁已移植到 `159.0.8154.107`，Windows 版已编译通过并在本机测过。** 与编译用的源码零容差双向核对一致。
> 常用网站、商店扩展安装、旧窗口升级和真实显卡上的 WebGL 还没测。
> 现有的 151 内核对应 `main` 分支上的那一套补丁。
>
> 159.0.8154.107 含 236 个安全修复，ungoogled-chromium 还没打标签。基座用待合并的更新：
> `https://github.com/Ahrotahn/ungoogled-chromium` 的提交 `bbad106a0920bbc2861c3196b60f7442200e85d9`。
> 合并后换成正式标签，并重新试打。
>
> 本次修掉两个老问题：
> - `016`：以前把所有未知格式都当成每像素 4 字节。网页读取 1～2 字节的格式时，会改写缓冲区外的内存，
>   144、148、151 实测都会。现在只处理 RGBA 和 ALPHA 两种格式。
> - `003`：以前改的是采样率，`new OfflineAudioContext(1, 4410, 44100).sampleRate` 报 44100.0078125，
>   网页一行代码就能识别。现在采样率保持真实值，只在渲染结果里按种子逐个样本扰动 1～2 个最小精度单位。
>
> 编译时还要注意：
> - `chrome.exe` 的版权信息里留着没替换的 `@LASTCHANGE_YEAR@`。
> - Windows SDK 从 10.0.26100 升到 10.0.28000，`TOOLCHAIN_HASH` 变为 `3bfcb536c8`，旧工具链不能直接用。

## 来源与归属

编号 `000`–`018` 的指纹补丁**移植自
[adryfish/fingerprint-chromium](https://github.com/adryfish/fingerprint-chromium)
tag `144.0.7559.132`**，由本项目 rebase 到 Chromium 151。该项目同为 BSD 3-Clause，
其补丁本身就是加在官方 ungoogled-chromium 之上的——`diff -rq` 逐字节确认过：
fingerprint-chromium 144 = ungoogled-chromium 144.0.7559.132-1 + 本目录的补丁 + series 条目，
此外没有任何改动。

编号 `019`–`028` 为本项目自研。

> ⚠ 上游延迟公开补丁：二进制先发，`patches/` 大约在下一版发布时才补进对应 tag。
> 148 与 151 的 tag 树里目前只有 README，能参照的永远是上一版。这也是本移植从 144 起步的原因。

## 与上游的两处**刻意不同**

**1. 不含 `007-shadow-root.patch` —— 已剔除。**

该补丁往 `Element.prototype` 上加了一个网页可见的 IDL 属性 `fakeShadowRoot`
（`ImplementedAs=FakeShadowRoot`，返回含 closed 在内的 shadow root）。后果是任何页面一行即可识别内核：

```js
'fakeShadowRoot' in Element.prototype                              // true
Object.getOwnPropertyNames(Element.prototype).includes('fakeShadowRoot')  // true
```

真实 Chrome 没有这个属性。它把「这是一个指纹伪装浏览器」直接写在脸上，
代价远大于它试图保护的任何一个指纹面。已在官方 148 与自编译 144 内核上实测确认存在
（`--headless --dump-dom` 探针）。

Chrome-Mask 不做自动化、不开 CDP，没有任何地方需要穿透 closed shadow root，删掉零损失。

**2. 不含 `021-cross-build-rc.patch` —— 已被上游吸收。**

Chromium 151 的 `build/toolchain/win/tool_wrapper.py` 中 `ExecRcWrapper` 已改为无条件转发给
`build/toolchain/win/rc/rc.py`，不再有 `raise RuntimeError('Must run on Windows.')`。
我们那个补丁做的正是这件事，现已多余。

**3. `015-canvas-measure-text.patch` 修正了上游的一处实现错误。**

`TextMetrics::Shuffle(double factor)` 内部是 `width_ *= factor` —— 它要的是**乘数**（应 ≈1.0），
而上游传进去的 `noise_x` 是 ±5e-6 量级的**偏移量**。后果是文本宽度被乘成接近零的负数：

```
measureText('mmmmmmmmmmlli').width
  上游（官方 148 与我们移植前的 151）:  Arial=-0.0003  Times New Roman=-0.0003 …
  真实 Chrome:                          Arial=287.8906 Times New Roman=275.5781 …
```

**真实浏览器不可能返回负的文本宽度**，这既是一眼可测的特征，也会破坏任何用 `measureText`
做布局的站点（canvas 图表、文本截断、字体度量探测）。已实测确认官方 148 内核同样中招 ——
这是上游缺陷而非移植引入。修法是传 `1.0 + noise_x`，保留噪声、恢复量纲。

## 维护提示

- 补丁按 `series` 顺序应用（追加进 ungoogled 的 `patches/series`）；`020` 必须在 `023` 之前（同一文件）。
- 全部补丁已针对 151 重新生成，**零模糊容差（`-F0`）下精确应用**，不需要 `-F3`。
- 未来 adryfish 公开 148/151 补丁后，可与本目录 `000`–`018` 对拆，检查其间的上游修正。

**下次升级大版本时先读 [`../docs/ungoogled-chromium-build.md`](../docs/ungoogled-chromium-build.md) 的「144 → 151 的移植」小节** ——
里面记着三个真实踩到的坑：脚本化改源码时 `str.replace()` 找不到锚点会静默不改；
`patch -F3` 会把代码放进语法正确但语义错误的位置（必须做锚点审计）；
以及用 `ninja -k 0` 一次暴露全部编译错误而不是一轮修一个。
