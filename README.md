# Chrome-Mask

Chromium 指纹浏览器 · Go + Wails v2 桌面应用。为每个 Profile 拉起隔离的浏览器窗口，带独立指纹与独立代理。

内核使用 [`adryfish/fingerprint-chromium`](https://github.com/adryfish/fingerprint-chromium)（ungoogled-chromium 分支，C++ 层指纹伪装），首次运行时自动下载。**不做 JS 注入** —— 伪装全部通过 `--fingerprint-*` 命令行参数完成，因为 JS 注入覆盖不到 Worker、ServiceWorker、嵌套 iframe 和出站 HTTP 头。

选型分析见 [`docs/fingerprint-browser-options.md`](docs/fingerprint-browser-options.md)，开发约定见 [`CLAUDE.md`](CLAUDE.md)。

## 运行

```powershell
.\buildwindows.bat          # 构建，产物复制到 ./chrome-mask.exe
wails dev                   # 开发（热重载）
wails build -clean          # 改了 App 方法签名或结构体字段后必须用这个
go test ./...               # 测试
go run scripts/check_fp.go -install   # 下载内核并验证可用
```

`wails` CLI 在 `~/go/bin/`。日志：`Get-Content chrome-mask.log -Wait`。

## 架构

```
main.go                     Wails 入口（options.App + Bind + OnShutdown）
app.go                      所有前端可调方法（Profile CRUD / 启停 / 代理 / 导入导出）
internal/
  browser/
    fpbrowser.go            内核下载与版本管理（GitHub releases，按平台选资产）
    fpflags.go              Profile → --fingerprint-* CLI 参数，版本感知
    launcher.go             exec.Command 启动 Chromium，管理会话与代理桥
  proxybridge/bridge.go     本地无认证代理，出站挂凭据（Chromium 会丢弃内联凭据）
  fingerprint/
    generator.go            按 OS 家族联动生成一致指纹
    devices.go              28 个真实机型预设
    kernel_version.go       版本源 = 已安装内核自身
  model/profile.go          Profile 数据结构
  profile/store.go          JSON 持久化（路径与版本自愈）
  proxypool/store.go        代理池持久化
frontend/dist/              原生 HTML/CSS/JS，无打包器
chromium-patches/           遗留：早期自编译 Chromium 方案，不参与构建
```

## 数据位置

全部在 `chrome-mask-data/` 下，复制该目录 + exe 即可迁移：

```
chrome-mask-data/
  profiles.json             map[id]*Profile
  proxies.json              map[id]*Proxy
  user-data/<profile-id>/   每个 Profile 的浏览器数据目录
  fp-chromium/              内核 + version.txt
```

## 功能

**Profile** — 随机生成（UA/UA-CH/时区/分辨率联动）、机型预设、编辑、克隆、导入导出、搜索过滤、标签、分组、批量启停删

**运行时** — 独立 user-data-dir / 代理 / 时区；启动统计；3 秒轮询运行状态；关闭应用自动清理进程

**代理** — 代理池、批量导入、代理测试（IP / 国家 / 城市 / 延迟）、**带认证代理自动本地桥接**（无认证弹窗）

**指纹** — 平台、平台版本、品牌版本、CPU 核心数、时区、语言、Accept-Language、窗口尺寸、WebRTC 策略；Canvas / WebGL / Audio / 字体 / ClientRects 噪声由 `--fingerprint` 种子在 C++ 层驱动，种子从 Profile ID 派生（同 Profile 稳定、跨 Profile 唯一）

**UI** — 暗色主题、6 语言、Toast 通知、事件驱动刷新

## 已知边界

Chrome 144+ 移除了一批指纹参数，以下面**内核不覆盖、我们也不注入**，会报告宿主机真实值：

`deviceMemory`、`colorDepth`、`pixelRatio`、`maxTouchPoints`、`navigator.vendor`、`pdfViewerEnabled`、`doNotTrack`、`screen.*`

这些字段在 UI 中标为锁定态。`screenW/H` 部分生效（用于 `--window-size`，让 `window.outer*` 自洽）。

macOS ARM / Linux ARM 无官方内核构建。

## 依赖

Edge WebView2 Runtime（Win10 21H2+ / Win11 默认已装）。
