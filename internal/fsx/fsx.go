package fsx

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var ErrExists = errors.New("file exists")

// Directory handles carry no buffered file writes.
func closeRoot(root *os.Root) {
	_ = root.Close()
}

func ReadProjectFile(rootDir, path string) ([]byte, error) {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, err
	}
	defer closeRoot(root)
	return root.ReadFile(filepath.Clean(path))
}

type fsDeps struct {
	openFile func(*os.Root, string, int, os.FileMode) (*os.File, error)
	write    func(*os.File, []byte) (int, error)
	chmod    func(*os.File, os.FileMode) error
	close    func(*os.File) error
	link     func(*os.Root, string, string) error
	remove   func(*os.Root, string) error
	rename   func(*os.Root, string, string) error
}

func defaultFSDeps() fsDeps {
	return fsDeps{
		openFile: (*os.Root).OpenFile,
		write:    (*os.File).Write,
		chmod:    (*os.File).Chmod,
		close:    (*os.File).Close,
		link:     (*os.Root).Link,
		remove:   (*os.Root).Remove,
		rename:   (*os.Root).Rename,
	}
}

func openTargetDir(rootDir, dir string) (*os.Root, error) {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, err
	}
	defer closeRoot(root)
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return root.OpenRoot(dir)
}

func AtomicWriteFile(rootDir, path string, data []byte, perm os.FileMode, overwrite bool) error {
	path = filepath.Clean(path)
	dir, err := openTargetDir(rootDir, filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("open target directory: %w", err)
	}
	defer closeRoot(dir)
	return atomicWriteFileWithDeps(dir, filepath.Base(path), data, perm, overwrite, defaultFSDeps())
}

func atomicWriteFileWithDeps(dir *os.Root, name string, data []byte, perm os.FileMode, overwrite bool, deps fsDeps) (err error) {
	tmpName := ".dev-vault-" + rand.Text()
	f, err := deps.openFile(dir, tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	defer func() {
		if tmpName != "" {
			if cleanErr := deps.remove(dir, tmpName); cleanErr != nil {
				err = errors.Join(err, fmt.Errorf("remove temp: %w", cleanErr))
			}
		}
	}()

	if _, err := deps.write(f, data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write temp: %w", err)
	}
	if err := deps.chmod(f, perm); err != nil {
		_ = f.Close()
		return fmt.Errorf("chmod temp: %w", err)
	}
	if err := deps.close(f); err != nil {
		return fmt.Errorf("close temp: %w", err)
	}

	if overwrite {
		if err := deps.rename(dir, tmpName, name); err != nil {
			return fmt.Errorf("rename temp to dest: %w", err)
		}
		tmpName = ""
		return nil
	}

	// Link publishes the complete file only if no other writer has claimed its name.
	if err := deps.link(dir, tmpName, name); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrExists
		}
		return fmt.Errorf("link temp to dest: %w", err)
	}
	return nil
}
