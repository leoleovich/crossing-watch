//go:build linux

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Use volatile RAM-backed storage on Linux when the operator has not
// configured a service directory. No installation changes are required.
// The cache disappears on reboot, is bounded, and belongs only to the
// current service account. If tmpfs is not usable, restart cold.
func defaultForecastResumePath(exe string) string {
	const root = "/dev/shm"
	const tmpfsMagic = 0x01021994
	var stat syscall.Statfs_t
	if syscall.Statfs(root, &stat) != nil || stat.Type != tmpfsMagic {
		return ""
	}
	return privateForecastResumePath(root, exe)
}

func privateForecastResumePath(root, exe string) string {
	key := sha256.Sum256([]byte(exe + "\x00" + os.Getenv("ADDR")))
	dir := filepath.Join(root, fmt.Sprintf("crossing-watch-%d-%s", os.Geteuid(), hex.EncodeToString(key[:8])))
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return ""
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return ""
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Geteuid()) {
		return ""
	}
	return filepath.Join(dir, "cw31-resume.gob")
}
