//go:build ignore

// Regenerates THIRD_PARTY_NOTICES.md from what the Windows build really links.
// Run after changing dependencies:
//
//	go run scripts/gen_notices.go
//
// Module licences come from the module cache; the kernels' come from licenses/.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const header = `# 第三方组件声明 / Third-party notices

Chrome-Mask 使用了下列第三方软件，各组件版权归其作者所有，许可证原文附后。
分发 chrome-mask.exe 时请一并附上本文件。

Chrome-Mask uses the third-party software below. Each component belongs to its
authors and is covered by its own licence, reproduced here. Ship this file with
chrome-mask.exe.

由 scripts/gen_notices.go 生成，请勿手改。 / Generated, do not edit by hand.

## 浏览器内核 / Browser kernels

chrome-mask.exe 不包含内核。官方内核由用户从 fingerprint-chromium 的发布页下载。
自编译内核基于 ungoogled-chromium，kernel-patches/ 中 000–018 移植自
fingerprint-chromium。如果随产品分发内核，Chromium 自身所含组件的声明见该内核的
chrome://credits 页面。

chrome-mask.exe contains no kernel. The default one is downloaded by the user
from the fingerprint-chromium releases. The self-built one is based on
ungoogled-chromium; patches 000–018 in kernel-patches/ were ported from
fingerprint-chromium. For the components inside Chromium itself, see
chrome://credits in that kernel.

## Xray

发布包在 chrome-mask-data/xray/ 里附带 Xray-core 26.11.9 官方发布包中的 xray.exe，
原样未改，不编入 chrome-mask.exe。它按 Mozilla Public License 2.0 授权，许可证原文是
同目录的 LICENSE，源码在 https://github.com/XTLS/Xray-core/tree/v26.11.9 。

The release package carries xray.exe from the official Xray-core 26.11.9 release
in chrome-mask-data/xray/, unmodified and not compiled into chrome-mask.exe. It is
licensed under the Mozilla Public License 2.0; the licence text is the LICENSE
file in that folder, and the source is at
https://github.com/XTLS/Xray-core/tree/v26.11.9 .
`

func isLicence(name string) bool {
	n := strings.ToLower(name)
	for _, k := range []string{"licen", "notice", "copying", "patents"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}

func main() {
	cmd := exec.Command("go", "list", "-tags", "desktop,production", "-deps", "-f",
		"{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{$.Dir}}|{{.Dir}}{{end}}{{end}}", ".")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}

	// Vendored code inside a module carries its own licence next to it, so look
	// in every directory between a linked package and its module root.
	found := map[string]map[string]string{}
	for _, line := range strings.Fields(strings.ReplaceAll(string(out), " ", "\x00")) {
		f := strings.Split(strings.ReplaceAll(line, "\x00", " "), "|")
		mod, dir, root := f[0], f[1], f[2]
		if found[mod] == nil {
			found[mod] = map[string]string{}
		}
		for {
			entries, err := os.ReadDir(dir)
			if err != nil {
				log.Fatal(err)
			}
			for _, e := range entries {
				if !e.IsDir() && isLicence(e.Name()) {
					p := filepath.Join(dir, e.Name())
					rel, _ := filepath.Rel(root, p)
					found[mod][filepath.ToSlash(rel)] = p
				}
			}
			if dir == root {
				break
			}
			dir = filepath.Dir(dir)
		}
	}

	var b strings.Builder
	b.WriteString(header)
	section := func(title, path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			log.Fatal(err)
		}
		text := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		fmt.Fprintf(&b, "\n### %s\n\n```text\n%s\n```\n", title, text)
	}
	section("Chromium", "licenses/chromium.txt")
	section("ungoogled-chromium", "licenses/ungoogled-chromium.txt")
	section("fingerprint-chromium", "licenses/fingerprint-chromium.txt")

	b.WriteString("\n## chrome-mask.exe 内含的组件 / Compiled into chrome-mask.exe\n")
	section("Go "+strings.TrimPrefix(runtime.Version(), "go"), filepath.Join(runtime.GOROOT(), "LICENSE"))
	mods := make([]string, 0, len(found))
	for m := range found {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	for _, m := range mods {
		if len(found[m]) == 0 {
			log.Fatalf("%s ships no licence file; add it by hand", m)
		}
		rels := make([]string, 0, len(found[m]))
		for r := range found[m] {
			rels = append(rels, r)
		}
		sort.Strings(rels)
		for _, r := range rels {
			section(m+" — "+r, found[m][r])
		}
	}
	if err := os.WriteFile("THIRD_PARTY_NOTICES.md", []byte(b.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d modules\n", len(mods))
}
