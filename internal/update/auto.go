package update

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Disabled reports whether automatic update checks are disabled.
func Disabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("RSK_NO_UPDATE_CHECK"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// StartAutoCheck returns a cached update notice and, when a check is due,
// starts a detached __update-check child. The calling command never waits for
// GitHub.
func StartAutoCheck() *Status {
	if Disabled() || os.Getenv("RSK_UPDATE_CHILD") == "1" {
		return nil
	}
	cache := LoadCache()
	now := time.Now()
	if status := cachedStatus(cache); status != nil {
		if cache.NotifiedAt.IsZero() || time.Since(cache.NotifiedAt) >= CheckInterval {
			return status
		}
		return nil
	}
	if !cache.NextCheckAt.IsZero() && now.Before(cache.NextCheckAt) {
		return nil
	}
	if !cache.CheckedAt.IsZero() && now.Sub(cache.CheckedAt) < CheckInterval {
		return nil
	}
	token, ok := acquireCheckLock()
	if !ok {
		return nil
	}
	cache.CheckedAt = now
	cache.AttemptCount++
	_ = SaveCache(cache)
	if err := spawnUpdateCheck(token); err != nil {
		recordCheckFailure(&cache, err, now)
		_ = SaveCache(cache)
		releaseCheckLock(token)
	}
	return nil
}

// RunBackgroundCheck performs the detached check and updates the cache.
func RunBackgroundCheck() error {
	defer releaseCheckLock(os.Getenv("RSK_UPDATE_LOCK"))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err := CheckNow(ctx)
	// Background failures are recorded in the cache and intentionally silent.
	_ = err
	return nil
}

func spawnUpdateCheck(lockToken string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devNull.Close()
	cmd := exec.Command(exe, "__update-check")
	cmd.Env = append(os.Environ(), "RSK_UPDATE_CHILD=1", "RSK_UPDATE_LOCK="+lockToken)
	cmd.Stdin = devNull
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	cmd.SysProcAttr = updateDetachAttr()
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func acquireCheckLock() (string, bool) {
	cachePath := CachePath()
	if cachePath == "" {
		return "", false
	}
	lockPath := cachePath + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return "", false
	}
	for attempt := 0; attempt < 2; attempt++ {
		tokenBytes := make([]byte, 16)
		if _, err := rand.Read(tokenBytes); err != nil {
			return "", false
		}
		token := hex.EncodeToString(tokenBytes)
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			if _, err := f.WriteString(token); err != nil {
				_ = f.Close()
				_ = os.Remove(lockPath)
				return "", false
			}
			_ = f.Close()
			return token, true
		}
		if !os.IsExist(err) {
			return "", false
		}
		if st, statErr := os.Stat(lockPath); statErr == nil && time.Since(st.ModTime()) > 2*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		return "", false
	}
	return "", false
}

func releaseCheckLock(token string) {
	if token == "" {
		return
	}
	cachePath := CachePath()
	if cachePath == "" {
		return
	}
	lockPath := filepath.Clean(cachePath + ".lock")
	data, err := os.ReadFile(lockPath)
	if err != nil || strings.TrimSpace(string(data)) != token {
		return
	}
	_ = os.Remove(lockPath)
}
