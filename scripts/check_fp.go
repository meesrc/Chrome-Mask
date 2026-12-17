//go:build ignore

// Run: go run scripts/check_fp.go          — report install status only
// Run: go run scripts/check_fp.go -install — download the recommended kernel if missing
//
// Verifies the managed fingerprint-chromium is discoverable by the same
// resolver the launcher uses at runtime, and that the binary actually runs.
package main

import (
	"context"
	"flag"
	"fmt"
	"os/exec"
	"strings"

	"github.com/ghostmask/ghostmask/internal/browser"
)

func main() {
	doInstall := flag.Bool("install", false, "download the kernel when not present")
	flag.Parse()

	browser.SetDataRoot("chrome-mask-data")

	if *doInstall {
		lastPhase := ""
		err := browser.InstallKernel(context.Background(), browser.RecommendedKernel(), func(phase string, done, total int64) {
			if phase != lastPhase {
				fmt.Printf("\n[%s] ", phase)
				lastPhase = phase
			}
			if total > 0 && phase == "download" {
				fmt.Printf("\r[download] %d/%d MB (%.0f%%)   ",
					done/1_000_000, total/1_000_000, float64(done)/float64(total)*100)
			}
		})
		fmt.Println()
		if err != nil {
			fmt.Printf("install failed: %v\n", err)
			return
		}
	}

	s := browser.GetFPStatus()
	fmt.Printf("Installed: %v\nVersion:   %s\nMajor:     %d\nPath:      %s\n",
		s.Installed, s.Version, browser.InstalledMajor(), s.Path)

	if !s.Installed {
		return
	}
	out, err := exec.Command(s.Path, "--version").Output()
	if err != nil {
		fmt.Printf("binary did not report a version: %v\n", err)
		return
	}
	fmt.Printf("Reports:   %s\n", strings.TrimSpace(string(out)))
}
