//go:build !windows

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

func runPlatformDesktopShell(appURL string, onExit func()) {
	defer onExit()
	openPosixAppWindow(appURL)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
}

func openPosixAppWindow(appURL string) {
	switch runtime.GOOS {
	case "darwin":
		chrome := `/Applications/Google Chrome.app/Contents/MacOS/Google Chrome`
		edge := `/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge`
		if _, err := os.Stat(edge); err == nil {
			_ = exec.Command(edge, "--app="+appURL, "--window-size=1240,800").Start()
			return
		}
		if _, err := os.Stat(chrome); err == nil {
			_ = exec.Command(chrome, "--app="+appURL, "--window-size=1240,800").Start()
			return
		}
		_ = exec.Command("open", appURL).Start()
	default:
		for _, bin := range []string{"microsoft-edge", "google-chrome", "chromium", "chromium-browser"} {
			if p, err := exec.LookPath(bin); err == nil {
				_ = exec.Command(p, "--app="+appURL, "--window-size=1240,800").Start()
				return
			}
		}
		_ = exec.Command("xdg-open", appURL).Start()
	}
}

func printHTMLToVectorPDF(ctx context.Context, htmlContent string) ([]byte, error) {
	var browser string
	for _, cand := range []string{
		`/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge`,
		`/Applications/Google Chrome.app/Contents/MacOS/Google Chrome`,
		"microsoft-edge", "google-chrome", "chromium", "chromium-browser",
	} {
		if filepath.IsAbs(cand) {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				browser = cand
				break
			}
		} else if p, err := exec.LookPath(cand); err == nil {
			browser = p
			break
		}
	}
	if browser == "" {
		return nil, os.ErrNotExist
	}

	tmpDir, err := os.MkdirTemp("", "anchorseek_pdf_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	htmlPath := filepath.Join(tmpDir, "playbook.html")
	pdfPath := filepath.Join(tmpDir, "playbook.pdf")
	if err := os.WriteFile(htmlPath, []byte(htmlContent), 0o600); err != nil {
		return nil, err
	}

	pCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pCtx, browser, "--headless", "--disable-gpu", "--no-sandbox", "--no-pdf-header-footer", "--print-to-pdf="+pdfPath, htmlPath)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(pdfPath)
}
