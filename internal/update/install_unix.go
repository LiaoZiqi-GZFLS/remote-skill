//go:build !windows

package update

import (
	"fmt"
	"io"
	"os"
)

func installExecutable(temp, target, _ string, _ int) (backup string, scheduled bool, logPath string, err error) {
	backup = target + ".old"
	_ = os.Remove(backup)
	if err := os.Link(target, backup); err != nil {
		if err := copyFile(target, backup); err != nil {
			return "", false, "", fmt.Errorf("create rollback copy: %w", err)
		}
	}
	if err := os.Rename(temp, target); err != nil {
		return "", false, "", fmt.Errorf("replace rsk executable: %w", err)
	}
	return backup, false, "", nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
