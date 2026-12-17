# Chrome-Mask

Chromium 指纹浏览器，Go + Wails v2 桌面应用（Windows）。每个窗口（Profile）是一个隔离的浏览器，有独立的指纹、代理和登录数据。

伪装全部在内核的 C++ 层完成，通过 `--fingerprint-*` 启动参数控制，**不注入 JS、不开调试端口**。

## 使用

需要 Windows 10 21H2 以上和 Edge WebView2 Runtime（Win11 与较新的 Win10 默认已装）。

1. 把 `chrome-mask.exe` 放进一个单独的文件夹，**从该文件夹启动**。数据会建在旁边的 `chrome-mask-data/`。
2. 首次启动点「立即安装」，从 GitHub 下载推荐的内核（约 190 MB，解压后约 400 MB）。其他版本在「系统设置 → 使用的内核」里选。
3. 「新建窗口」→ 按需选代理 →「创建并启动」。

注意：

- **换电脑用「迁移数据」**，不要直接复制文件夹。Cookie 的密钥绑定在原电脑的 Windows 账号上，直接复制会丢失登录状态。
- **访问密码忘了无法找回。** 它加密窗口列表和代理配置；各窗口的浏览器数据不在加密范围内。
- **内核只能往高版本换。** 被高版本打开过的窗口，低版本内核打不开，程序会拦下并提示。
- 迁移时没设密码的迁移包是明文的，等同于账号本身，不要外发。
- 出问题先到「系统设置 → 诊断」打开日志再复现。日志在 `chrome-mask.exe` 旁边的 `chrome-mask.log`，代理密码会被隐去，但含窗口 ID 和启动参数。

## 功能

- **窗口**：随机指纹、28 个机型预设、编辑、克隆、分组、拖动排序、搜索、批量启停删、记忆标签页
- **代理**：http / https / socks5，支持账号密码（不弹认证框）、批量导入、连通测试；改了代理池会同步到使用它的窗口
- **安全**：可选访问密码，窗口列表和代理配置用 AES-256-GCM 加密
- **迁移**：连同登录状态一起搬到另一台电脑
- **界面**：11 种语言（简中、繁中、英、日、韩、德、法、西、葡、俄、越）

## 内核

| | 官方内核（默认） | 自编译内核 |
|---|---|---|
| 来源 | [fingerprint-chromium](https://github.com/adryfish/fingerprint-chromium)，在程序内选版本下载：148（推荐）、144 | [ungoogled-chromium](https://github.com/ungoogled-software/ungoogled-chromium) 151 + [`kernel-patches/`](kernel-patches/) |
| 安装 | 程序内一键，下载后校验 SHA-256 | 放进 `chrome-mask-data/chromium-kernel/`，在「系统设置」里选 |
| 伪装 `screen.*`、内存 | 不支持 | 支持 |
| 网页可识别的标识 | 有：`'fakeShadowRoot' in Element.prototype` | 无 |
| 应用商店一键安装扩展 | 不支持 | 支持 |

只提供测试过的版本，新增步骤见 [`docs/kernel-release-checklist.md`](docs/kernel-release-checklist.md)。官方 150 会卡死部分网页，没有收录。

自编译步骤见 [`docs/ungoogled-chromium-build.md`](docs/ungoogled-chromium-build.md)。

## 已知边界

- **两种内核都报宿主机真实值**：`colorDepth`、`devicePixelRatio`、`maxTouchPoints`、`navigator.vendor`、`pdfViewerEnabled`、`doNotTrack`。界面上列为只读。
- **官方内核另外两项**：`screen.*` 是宿主机真实值（分辨率只决定窗口大小）；`deviceMemory` 固定为 8。
- **GPU 默认不伪装**，如实上报本机显卡，所以同一台电脑上的窗口显示相同的显卡。
- **网页翻译不可用**：缺少 Google API key，可装翻译扩展代替。
- 不支持模拟 Android：桌面内核做不到。

## 开发

```powershell
.\buildwindows.bat                          # 构建，产物在 build\bin\chrome-mask.exe
.\buildwindows.bat clean                    # 全量重建；改了 App 方法签名或结构体字段后用
cd build\bin; .\chrome-mask.exe             # 运行：一律在 build\bin 下
go test ./...                               # Go 测试
node --test frontend/tests/app.test.mjs     # 前端测试
```

**不要直接运行 `wails build -clean`**：它会清空 `build\bin`，连同里面的用户数据。

需要 Go、[Wails v2 CLI](https://wails.io/)（装在 `~/go/bin`）；前端测试需要 Node。架构和开发约定见 [`CLAUDE.md`](CLAUDE.md)，内核选型经过见 [`docs/fingerprint-browser-options.md`](docs/fingerprint-browser-options.md)。

```
main.go, app.go        入口；前端可调用的全部方法
internal/
  browser/             内核下载与选择、Profile → 启动参数、启动与回收进程
  fingerprint/         指纹生成、机型预设
  profile/ proxypool/  窗口列表与代理池的存储
  proxybridge/         本地代理桥：替浏览器向上游提交账号密码
  settings/ secretstore/  设置、访问密码、静态加密
  migrate/             迁移包
  logging/             日志（默认关闭，写入前隐去代理密码）
  uierr/ fsutil/ model/   可翻译的错误码、原子写文件、数据结构
frontend/dist/         手写 HTML/CSS/JS，无打包器；文案全部在 i18n.js
kernel-patches/        自编译内核的补丁集
```

## 第三方组件

见 [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)。

## 许可

闭源，保留全部权利，见 [`LICENSE`](LICENSE)。第三方组件和移植的内核补丁按各自许可证执行。用户协议和发布说明在 [`docs/release/`](docs/release/)。
