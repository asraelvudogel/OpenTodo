//go:build linux

package vault

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"syscall"

	"golang.org/x/sys/unix"
)

func localRootIdentity(info fs.FileInfo) (string, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", fmt.Errorf("cannot identify local vault filesystem")
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), nil
}

func localRenameExclusive(root *os.Root, src, dst string) error {
	a, err := root.Open(path.Dir(src))
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := root.Open(path.Dir(dst))
	if err != nil {
		return err
	}
	defer b.Close()
	return unix.Renameat2(int(a.Fd()), path.Base(src), int(b.Fd()), path.Base(dst), unix.RENAME_NOREPLACE)
}

func localDirectoryWritable(root *os.Root, name string) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return unix.Faccessat(int(f.Fd()), ".", unix.W_OK|unix.X_OK, unix.AT_EACCESS)
}
