//go:build !linux

package vault

import (
	"fmt"
	"io/fs"
	"os"
)

func localRootIdentity(fs.FileInfo) (string, error) {
	return "", fmt.Errorf("local vault mode requires Linux")
}
func localRenameExclusive(*os.Root, string, string) error {
	return fmt.Errorf("local vault mode requires Linux")
}

func localDirectoryWritable(*os.Root, string) error {
	return fmt.Errorf("local vault mode requires Linux")
}
