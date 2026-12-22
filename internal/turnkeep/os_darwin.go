package turnkeep

import (
	"io/fs"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// changeTime is when the file's content, name or mode last changed, and its
// inode: a program can set the modification time and not this.
func changeTime(info fs.FileInfo) (int64, uint64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return st.Ctimespec.Nano(), st.Ino
}

// cloneFile makes to a copy of the open file that shares its blocks. It fails
// across volumes, and where the volume is not APFS. It takes the file and not
// its path, which a link planted meanwhile could lead out of the folder.
func cloneFile(from *os.File, to string) error {
	return unix.Fclonefileat(int(from.Fd()), unix.AT_FDCWD, to, 0)
}
