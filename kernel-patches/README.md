# kernel-patches —— Chrome-Mask 自编译内核的补丁集

加在官方 [ungoogled-chromium](https://github.com/ungoogled-software/ungoogled-chromium)
（BSD 3-Clause，版权见 `licenses/ungoogled-chromium.txt`）之上的指纹补丁。**一个 Chromium 大版本一个目录**，
各目录互相独立、各自完整。

补丁按 BSD 3-Clause 授权，见 [`LICENSE`](LICENSE)。

## 版本

| 版本 | 位置 | 基座 | 状态 |
|---|---|---|---|
| 159 | [`159/`](159/) | ungoogled-chromium `159.0.8154.107` | 当前版本 |
| 151 | git 标记 `kernel-patches-151`（旧的平铺布局，补丁直接在 `kernel-patches/` 下） | ungoogled-chromium 151 | 已被 159 取代 |

## 目录约定

```
kernel-patches/
  README.md          本文件：版本列表、来源、所有版本通用的说明
  <大版本>/
    README.md        该版本的基座、状态、实测范围、特有的注意事项
    series           应用顺序
    NNN-*.patch      补丁
```

- **目录名是 Chromium 大版本号**（`159`）。同一大版本内升小版本就地更新，并在该目录的 README 里改基座版本。
- **每个目录是完整的一套**，不引用别的目录里的补丁。同一个补丁在两个版本里上下文不同，
  共用一份就得靠模糊匹配才能应用，而模糊匹配会把代码放错位置。
- **补丁编号跨版本保持不变**：`019` 在每个版本里都是屏幕伪装。某个版本不需要的补丁直接缺号，不重排。
- `series` 里的路径是补丁在 ungoogled-chromium 树里的位置（`extra/chromemask/NNN-*.patch`），
  与本仓库的目录无关，各版本写法相同。
- 文件按字节原样保存（`.gitattributes` 关掉了换行转换），不要让编辑器改写换行。

## 新增一个版本

1. 复制最新版本的目录为 `<新版本>/`。
2. 试打：`python scripts/try_kernel_patches.py <完整版本号> <空目录> kernel-patches/<新版本>`。
   `F0` 之外的结果都要逐个看代码落在了哪里。
3. 在新版本的源码树上重新生成补丁，直到零模糊容差（`-F0`）下全部精确应用。
4. 写该目录的 `README.md`，并在上面的版本表里加一行。
5. 旧版本目录保留，直到不再发布那个版本的内核。

## 来源与归属

编号 `000`–`018` 的指纹补丁**移植自
[adryfish/fingerprint-chromium](https://github.com/adryfish/fingerprint-chromium)
tag `144.0.7559.132`**，由本项目先后 rebase 到 Chromium 151、159；每个版本目录里是针对该版本重新生成的一份。该项目同为 BSD 3-Clause，
其补丁本身就是加在官方 ungoogled-chromium 之上的——`diff -rq` 逐字节确认过：
fingerprint-chromium 144 = ungoogled-chromium 144.0.7559.132-1 + 这些补丁 + series 条目，
此外没有任何改动。

编号 `019`–`029` 为本项目自研。

> ⚠ 上游延迟公开补丁：二进制先发，`patches/` 大约在下一版发布时才补进对应 tag。
> 148 与 151 的 tag 树里目前只有 README，能参照的永远是上一版。这也是本移植从 144 起步的原因。

## 与上游的三处**刻意不同**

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

- 补丁按 `series` 顺序应用（追加进 ungoogled 的 `patches/series`）。
- **不要留着靠 `patch -F3` 才能应用的补丁**：每个版本的补丁都要在该版本上重新生成到 `-F0` 精确应用。
- 未来 adryfish 公开 148/151 补丁后，可与 `000`–`018` 对拆，检查其间的上游修正。

**升级大版本时记住三个真实踩到的坑**：脚本化改源码时 `str.replace()` 找不到锚点会静默不改；
`patch -F3` 会把代码放进语法正确但语义错误的位置（必须做锚点审计）；
以及用 `ninja -k 0` 一次暴露全部编译错误而不是一轮修一个。
