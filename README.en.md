[简体中文](README.md) | **English**

# Chrome-Mask

A Chromium fingerprint browser manager: a Go + Wails v2 desktop app for Windows. Each window (profile) is an isolated browser with its own fingerprint, proxy and login data.

All spoofing happens in the kernel's C++ layer and is controlled by `--fingerprint-*` launch flags. **No JavaScript is injected and no debugging port is opened.**

## Usage

Requires Windows 10 21H2 or later and the Edge WebView2 Runtime (preinstalled on Windows 11 and recent Windows 10).

1. Put `chrome-mask.exe` in a folder of its own and **start it from that folder**. Data is created next to it in `chrome-mask-data/`.
2. On first start click "Install Now" to download the recommended kernel from GitHub (about 190 MB, about 400 MB unpacked). Pick other versions under "Settings → Kernel in use".
3. "New" → choose a proxy if you need one → "Create & Launch".

Notes:

- **Use "Migrate data" to move to another computer.** Do not copy the folder. The cookie key is tied to the Windows account on the original computer, so a plain copy loses every login.
- **A forgotten access password cannot be recovered.** It encrypts the window list and the proxy settings; each window's browser data is not covered.
- **Kernels only move up.** A window that a newer kernel has opened cannot be opened by an older one; the app stops it and tells you.
- A migration bundle exported without a password is plain text. It is as good as the accounts themselves, so do not send it to anyone.
- When something goes wrong, turn on logging under "Settings → Diagnostics" and reproduce it. The log is `chrome-mask.log` next to `chrome-mask.exe`. Proxy passwords are removed from it, but it contains window IDs and launch flags.

## Features

- **Windows**: random fingerprints, 28 device presets, edit, clone, groups, drag to reorder, search, start/stop/delete in bulk, restore tabs. A window can have its own password and can be hidden (it is listed only when you search for its full name).
- **Proxies**: http / https / socks5 with username and password (no login prompt), bulk import, connectivity test. A change to the proxy pool is carried to the windows that use it.
- **Xray nodes**: VLESS / VMess / Trojan / Shadowsocks. Paste a share link or fill in the fields. The release package already carries the official `xray.exe` from [Xray](https://github.com/XTLS/Xray-core) in `chrome-mask-data/xray/`, so it works once unpacked.
- **Security**: optional access password; the window list and proxy settings are encrypted with AES-256-GCM.
- **Migration**: move to another computer with logins intact.
- **Interface**: 11 languages (Simplified Chinese, Traditional Chinese, English, Japanese, Korean, German, French, Spanish, Portuguese, Russian, Vietnamese).

## Kernels

| | Official kernel (default) | Self-built kernel |
|---|---|---|
| Source | [fingerprint-chromium](https://github.com/adryfish/fingerprint-chromium), downloaded in the app: 148 (recommended), 144 | [ungoogled-chromium](https://github.com/ungoogled-software/ungoogled-chromium) 159 + [`kernel-patches/159/`](kernel-patches/159/) |
| Install | One click in the app; the SHA-256 is checked after download | Put it in `chrome-mask-data/chromium-kernel/`, or use "Add a custom kernel…" in Settings to install a zip from a download address, then select it |
| Spoofs `screen.*` and memory | No | Yes |
| Marker a web page can detect | Yes: `'fakeShadowRoot' in Element.prototype` | None |
| One-click extension install from the Chrome Web Store | No | Yes |

Only tested versions are offered. Official 150 freezes some pages and is not included.

For where the patches come from and what each one does, see [`kernel-patches/README.md`](kernel-patches/README.md) (in Chinese).

## Known limits

- **Both kernels report the host's real values** for `colorDepth`, `devicePixelRatio`, `maxTouchPoints`, `navigator.vendor`, `pdfViewerEnabled` and `doNotTrack`. The interface shows them as read-only.
- **Two more on the official kernel**: `screen.*` is the host's real value (the resolution setting only sets the window size), and `deviceMemory` is always 8.
- **The GPU is not spoofed by default.** The real graphics card is reported, so every window on one computer shows the same card.
- **Page translation does not work**: it needs a Google API key. Install a translation extension instead.
- Android cannot be emulated: a desktop kernel cannot do it.

## Development

```powershell
.\buildwindows.bat                          # build; output is build\bin\chrome-mask.exe
.\buildwindows.bat clean                    # full rebuild; use after changing an App method signature or a struct field
cd build\bin; .\chrome-mask.exe             # run: always from build\bin
go test ./...                               # Go tests
node --test frontend/tests/app.test.mjs     # frontend tests
```

**Do not run `wails build -clean` directly**: it empties `build\bin`, including the user data inside it.

Requires Go and the [Wails v2 CLI](https://wails.io/) 2.13.0. The frontend tests need Node.

```powershell
go -C tools install tool                    # installs the Wails CLI into ~/go/bin
python scripts/package_release.py 1.2.2     # packs the release into build\dist, xray.exe included
```

**Install the Wails CLI with the command above, not with `go install …/cmd/wails@v2.13.0`.** The latter brings a `golang.org/x/tools` that is too old: with a newer Go installed, `wails build` stops with `package "errors" without types was imported`. `tools/go.mod` pins a version that works.

The build script uses the Go version on the `toolchain` line of `go.mod`, and releases are built with it. Plain `wails build` uses the Go that is installed.

```
main.go, app.go        entry point; every method the frontend can call
internal/
  browser/             kernel download and selection, profile → launch flags, starting and reaping processes
  fingerprint/         fingerprint generation, device presets
  profile/ proxypool/  storage for the window list and the proxy pool
  proxybridge/         local proxy bridge: sends the username and password upstream for the browser
  xray/                Xray nodes: parses share links, starts the external xray program
  settings/ secretstore/  settings, access password, encryption at rest
  migrate/             migration bundles
  logging/             logging (off by default; proxy passwords are removed before writing)
  uierr/ fsutil/ model/   translatable error codes, atomic file writes, data structures
frontend/dist/         hand-written HTML/CSS/JS, no bundler; all text is in i18n.js
kernel-patches/        patches for the self-built kernel, one folder per Chromium major version
tools/                 separate module that pins the Wails CLI and its dependencies; only used to install the tool
```

## Third-party components

See [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).

## Licence

The manager app is released under the [GNU GPL v3](LICENSE); the copyright notice is in [`NOTICE`](NOTICE). If you distribute a modified version, you must publish its source under the GPL v3 as well.

The kernel patches in [`kernel-patches/`](kernel-patches/) modify Chromium code and are licensed under [BSD 3-Clause](kernel-patches/LICENSE), the same as Chromium. Third-party components keep their own licences.
