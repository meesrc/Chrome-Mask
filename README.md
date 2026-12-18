**简体中文** | [English](README.en.md)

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

- **窗口**：随机指纹、28 个机型预设、编辑、克隆、分组、拖动排序、搜索、批量启停删、记忆标签页；单个窗口可设访问密码、可隐藏（搜索完整名称才列出）
- **代理**：http / https / socks5，支持账号密码（不弹认证框）、批量导入、连通测试；改了代理池会同步到使用它的窗口
- **Xray 节点**：VLESS / VMess / Trojan / Shadowsocks，粘贴分享链接或逐项填写。发布包已附带 [Xray](https://github.com/XTLS/Xray-core) 官方的 `xray.exe`（在 `chrome-mask-data/xray/`），解压即可用
- **安全**：可选访问密码，窗口列表和代理配置用 AES-256-GCM 加密
- **迁移**：连同登录状态一起搬到另一台电脑
- **界面**：11 种语言（简中、繁中、英、日、韩、德、法、西、葡、俄、越）

## 内核

| | 官方内核（默认） | 自编译内核 |
|---|---|---|
| 来源 | [fingerprint-chromium](https://github.com/adryfish/fingerprint-chromium)，在程序内选版本下载：148（推荐）、144 | [ungoogled-chromium](https://github.com/ungoogled-software/ungoogled-chromium) 159 + [`kernel-patches/159/`](kernel-patches/159/) |
| 安装 | 程序内一键，下载后校验 SHA-256 | 放进 `chrome-mask-data/chromium-kernel/`，或在「系统设置」里用「添加自定义内核…」从下载地址安装（zip），再选中 |
| 伪装 `screen.*`、内存 | 不支持 | 支持 |
| 网页可识别的标识 | 有：`'fakeShadowRoot' in Element.prototype` | 无 |
| 应用商店一键安装扩展 | 不支持 | 支持 |

只提供测试过的版本。官方 150 会卡死部分网页，没有收录。

补丁集的来源和每个补丁的作用见 [`kernel-patches/README.md`](kernel-patches/README.md)。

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

需要 Go 和 [Wails v2 CLI](https://wails.io/) 2.13.0；前端测试需要 Node。

```powershell
go -C tools install tool                    # 安装 Wails CLI 到 ~/go/bin
python scripts/package_release.py 1.2.2     # 打发布包到 build\dist，含 xray.exe
```

**请用上面这条命令安装 Wails CLI，不要用 `go install …/cmd/wails@v2.13.0`。** 后者带的 `golang.org/x/tools` 太旧，本机 Go 比它新时 `wails build` 会报 `package "errors" without types was imported`；`tools/go.mod` 把它固定在能用的版本。

构建脚本按 `go.mod` 里 `toolchain` 一行固定 Go 版本，发布版本用它构建；直接运行 `wails build` 则使用本机安装的 Go。

```
main.go, app.go        入口；前端可调用的全部方法
internal/
  browser/             内核下载与选择、Profile → 启动参数、启动与回收进程
  fingerprint/         指纹生成、机型预设
  profile/ proxypool/  窗口列表与代理池的存储
  proxybridge/         本地代理桥：替浏览器向上游提交账号密码
  xray/                Xray 节点：解析分享链接、启动外置的 xray 程序
  settings/ secretstore/  设置、访问密码、静态加密
  migrate/             迁移包
  logging/             日志（默认关闭，写入前隐去代理密码）
  uierr/ fsutil/ model/   可翻译的错误码、原子写文件、数据结构
frontend/dist/         手写 HTML/CSS/JS，无打包器；文案全部在 i18n.js
kernel-patches/        自编译内核的补丁集，一个 Chromium 大版本一个目录
tools/                 固定 Wails CLI 及其依赖版本的独立模块，只用于安装工具
```

## 第三方组件

见 [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)。

## 许可

管理程序以 [GNU GPL v3](LICENSE) 开源，版权声明见 [`NOTICE`](NOTICE)。分发修改版时必须同样以 GPL v3 公开源码。

[`kernel-patches/`](kernel-patches/) 里的内核补丁改的是 Chromium 的代码，按 [BSD 3-Clause](kernel-patches/LICENSE) 授权，与 Chromium 一致。第三方组件按各自许可证执行。
