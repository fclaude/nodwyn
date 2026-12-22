//go:build !darwin

package turnkeep

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// changeTime is when the file's content, name or mode last changed, and its
// inode: a program can set the modification time and not this.
func changeTime(info fs.FileInfo) (int64, uint64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return st.Ctim.Nano(), st.Ino
}

// cloneFile is macOS's: elsewhere a copy is a copy, which the kernel shares
// where the file system can (copy_file_range, through io.Copy).
func cloneFile(*os.File, string) error { return errors.ErrUnsupported }
