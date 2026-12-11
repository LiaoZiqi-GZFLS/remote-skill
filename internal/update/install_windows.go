//go:build windows

package update

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

const createNoWindow = 0x08000000

const windowsUpgradeScript = `
$ErrorActionPreference = "Stop"
$target = $env:RSK_UPGRADE_TARGET
$new = $env:RSK_UPGRADE_NEW
$backup = $env:RSK_UPGRADE_BACKUP
$log = $env:RSK_UPGRADE_LOG
try {
  Wait-Process -Id ([int]$env:RSK_UPGRADE_PARENT) -Timeout 120 -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 300
  if (Test-Path -LiteralPath $backup) {
    Remove-Item -LiteralPath $backup -Force
  }
  Move-Item -LiteralPath $target -Destination $backup -Force
  try {
    Move-Item -LiteralPath $new -Destination $target -Force
    Unblock-File -LiteralPath $target -ErrorAction SilentlyContinue
    & $target version | Out-Null
    if ($LASTEXITCODE -ne 0) {
      throw "downloaded rsk failed its version check"
    }
    Add-Content -LiteralPath $log -Value ("{0:o} upgraded to rsk {1}" -f (Get-Date).ToUniversalTime(), $env:RSK_UPGRADE_VERSION)
  } catch {
    if (Test-Path -LiteralPath $target) {
      Remove-Item -LiteralPath $target -Force
    }
    if (Test-Path -LiteralPath $backup) {
      Move-Item -LiteralPath $backup -Destination $target -Force
    }
    Add-Content -LiteralPath $log -Value ("{0:o} upgrade failed: {1}" -f (Get-Date).ToUniversalTime(), $_)
  }
} catch {
  Add-Content -LiteralPath $log -Value ("{0:o} upgrade helper failed: {1}" -f (Get-Date).ToUniversalTime(), $_)
} finally {
  Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
}
`

func installExecutable(temp, target, newVersion string, parentPID int) (backup string, scheduled bool, logPath string, err error) {
	backup = target + ".old"
	logPath = target + ".upgrade.log"
	script, err := os.CreateTemp(filepath.Dir(target), ".rsk-upgrade-*.ps1")
	if err != nil {
		return "", false, "", err
	}
	scriptPath := script.Name()
	if _, err := script.WriteString(windowsUpgradeScript); err != nil {
		_ = script.Close()
		_ = os.Remove(scriptPath)
		return "", false, "", err
	}
	if err := script.Close(); err != nil {
		_ = os.Remove(scriptPath)
		return "", false, "", err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		_ = os.Remove(scriptPath)
		return "", false, "", err
	}
	defer logFile.Close()

	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
	cmd.Env = append(os.Environ(),
		"RSK_UPGRADE_PARENT="+strconv.Itoa(parentPID),
		"RSK_UPGRADE_TARGET="+target,
		"RSK_UPGRADE_NEW="+temp,
		"RSK_UPGRADE_BACKUP="+backup,
		"RSK_UPGRADE_LOG="+logPath,
		"RSK_UPGRADE_VERSION="+NormalizeVersion(newVersion),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow | createNewProcessGroup,
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = os.Remove(scriptPath)
		return "", false, "", fmt.Errorf("start upgrade helper: %w", err)
	}
	_ = cmd.Process.Release()
	return backup, true, logPath, nil
}
