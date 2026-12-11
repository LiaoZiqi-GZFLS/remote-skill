//go:build windows

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallExecutableWindows(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "rsk.cmd")
	temp := filepath.Join(dir, ".rsk.new.cmd")
	if err := os.WriteFile(target, []byte("@echo off\r\necho old client\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(temp, []byte("@echo off\r\necho rsk 99.0.1 (api 1)\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	parent := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Start-Sleep -Milliseconds 300")
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	backup, scheduled, logPath, err := installExecutable(temp, target, "99.0.1", parent.Process.Pid)
	if err != nil {
		_ = parent.Process.Kill()
		t.Fatal(err)
	}
	_ = parent.Wait()
	if !scheduled || backup != target+".old" {
		t.Fatalf("install result: backup=%q scheduled=%v", backup, scheduled)
	}

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(target)
		replaced := strings.Contains(string(data), "rsk 99.0.1")
		if replaced {
			old, _ := os.ReadFile(backup)
			if !strings.Contains(string(old), "old client") {
				t.Fatalf("backup was not preserved: %q", old)
			}
		}
		logData, _ := os.ReadFile(logPath)
		if replaced && strings.Contains(string(logData), "upgraded") {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	logData, _ := os.ReadFile(logPath)
	t.Fatalf("Windows helper did not replace target; log=%q", logData)
}
