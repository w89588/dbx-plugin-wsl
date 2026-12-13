//go:build windows

package winenv

import (
	"context"
	"encoding/base64"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func SelectFolder() (string, error) { return selectPath("FolderBrowserDialog") }
func SelectFile(save bool) (string, error) {
	if save {
		return selectPath("SaveFileDialog")
	}
	return selectPath("OpenFileDialog")
}

// class is chosen by this package. Never interpolate a user path into PowerShell.
func selectPath(class string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	property := "FileName"
	if class == "FolderBrowserDialog" {
		property = "SelectedPath"
	}
	script := "Add-Type -AssemblyName System.Windows.Forms; $dialog=New-Object System.Windows.Forms." + class + "; try { if ($dialog.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($dialog." + property + ")) } } finally { $dialog.Dispose() }"
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	raw, err := cmd.Output()
	if err != nil {
		return "", err
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	return string(decoded), err
}
