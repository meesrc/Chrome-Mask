# 159 —— ungoogled-chromium 159.0.8154.107

本目录是 Chromium 159 的补丁集：27 个补丁加 `series`。来源、与上游的差异和通用的维护规则见
[`../README.md`](../README.md)。

| | |
|---|---|
| 基座 | [ungoogled-chromium](https://github.com/ungoogled-software/ungoogled-chromium) `159.0.8154.107` |
| 构建脚本 | [`scripts/kernel-159/`](../../scripts/kernel-159/) |
| 能力声明 | `screen-spoofing`、`device-memory`（[`capabilities.txt`](../../scripts/kernel-159/capabilities.txt)） |
| 应用方式 | 零模糊容差（`-F0`）下全部精确应用 |

## 状态

> **2026-12-17：补丁已移植到 `159.0.8154.107`，Windows 版已编译通过。** 与编译用的源码零容差双向核对一致。
> 2026-12-18 实测通过：常用网站、商店扩展安装、旧窗口从 151 升级、带密码的代理、30 分钟连续浏览。
> **真实显卡上的 WebGL 还没测**（测试机是没有显卡的虚拟机）。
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

> 2026-12-29 新增两个补丁：
> - `030-canvas-noise-consistency.patch`：画布噪声只加在画过文字或路径的画布上，只落在抗锯齿混合像素上，
>   所有读取与复制路径共用同一份加噪结果；顺带修正 `writable_addr` 宏缺括号（纯色区域被误判为边缘）、
>   toDataURL 重复加噪、编码时对任意图片加噪。已知限制：先画文字再 putImageData 并读回，能看出噪声。
> - `031-client-hints-engine-version.patch`：未传品牌版本时，client hints 用内核自身版本而不是写死的 144。

## 本版本的顺序约束

`020` 必须在 `023` 之前（两者改同一个文件）。
