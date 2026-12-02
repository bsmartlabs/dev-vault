package fsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
)

func TestAtomicWriteFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join("sub", "out")
	if err := AtomicWriteFile(root, path, []byte("first"), 0o600, false); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(root, path, []byte("second"), 0o600, false); !errors.Is(err, ErrExists) {
		t.Fatalf("expected ErrExists, got %v", err)
	}
	assertFile := func(want string) {
		t.Helper()
		got, err := ReadProjectFile(root, path)
		if err != nil || !bytes.Equal(got, []byte(want)) {
			t.Fatal("unexpected file contents", err)
		}
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
			t.Fatal("expected a private file", err)
		}
	}
	assertFile("first")
	if err := AtomicWriteFile(root, path, []byte("second"), 0o600, true); err != nil {
		t.Fatal(err)
	}
	assertFile("second")
}

func TestAtomicWriteFile_NormalizesMappedPath(t *testing.T) {
	root := t.TempDir()
	if err := AtomicWriteFile(root, "sub/file/", []byte("fixture"), 0o600, false); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadProjectFile(root, "sub/file"); err != nil || string(data) != "fixture" {
		t.Fatal("pull and push resolved different names for the same mapped file", err)
	}
}

func TestAtomicWriteFile_PreservesExistingDirectory(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "target")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(root, "target", []byte("fixture"), 0o600, true); err == nil {
		t.Fatal("expected an error replacing a directory")
	}
	info, err := os.Stat(dest)
	if err != nil || !info.IsDir() {
		t.Fatal("original directory was removed")
	}
}

func TestProjectFiles_ResolveRelativeDirectoryLink(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("config", filepath.Join(root, "current")); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(root, "current/nested/out", []byte("fixture"), 0o600, true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"config/nested/out", "current/nested/out"} {
		if data, err := ReadProjectFile(root, path); err != nil || string(data) != "fixture" {
			t.Fatal("expected the file through the directory and its alias", err)
		}
	}
}

func TestProjectFiles_RejectInvalidRootAndParent(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing")
	if _, err := ReadProjectFile(missing, "out"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing project root, got %v", err)
	}
	if err := AtomicWriteFile(missing, "out", nil, 0o600, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing project root, got %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(root, "file/out", nil, 0o600, false); err == nil {
		t.Fatal("expected error creating a directory over a regular file")
	}
	// An absolute link is outside the os.Root contract, even if its target is local.
	if err := os.Symlink(root, filepath.Join(root, "absolute")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProjectFile(root, "absolute/file"); err == nil {
		t.Fatal("expected an absolute link to be refused")
	}
	if err := AtomicWriteFile(root, "absolute/out", nil, 0o600, true); err == nil {
		t.Fatal("expected an absolute directory link to be refused")
	}
}

func TestAtomicWriteFile_ConcurrentWritersWithoutOverwrite(t *testing.T) {
	root := t.TempDir()
	const writers = 16
	var results [writers]error
	var workers sync.WaitGroup
	start := make(chan struct{})
	for i := range writers {
		workers.Go(func() {
			<-start
			results[i] = AtomicWriteFile(root, "out", []byte(strconv.Itoa(i)), 0o600, false)
		})
	}
	close(start)
	workers.Wait()

	winner := -1
	for i, err := range results {
		switch {
		case err == nil:
			if winner != -1 {
				t.Fatal("multiple writers published the same file")
			}
			winner = i
		case !errors.Is(err, ErrExists):
			t.Fatal(err)
		}
	}
	got, err := ReadProjectFile(root, "out")
	if winner == -1 || err != nil || string(got) != strconv.Itoa(winner) {
		t.Fatal("the successful writer's file was not preserved", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatal("expected only the published file", err)
	}
}

func TestAtomicWriteFile_PreservesPreviousFileOnFailure(t *testing.T) {
	failure := errors.New("filesystem failure")
	cases := []struct {
		name      string
		overwrite bool
		fail      func(*fsDeps)
	}{
		{"open", true, func(d *fsDeps) {
			d.openFile = func(*os.Root, string, int, os.FileMode) (*os.File, error) { return nil, failure }
		}},
		{"write", true, func(d *fsDeps) { d.write = func(*os.File, []byte) (int, error) { return 0, failure } }},
		{"chmod", true, func(d *fsDeps) { d.chmod = func(*os.File, os.FileMode) error { return failure } }},
		{"close", true, func(d *fsDeps) { d.close = func(f *os.File) error { return errors.Join(f.Close(), failure) } }},
		{"rename", true, func(d *fsDeps) { d.rename = func(*os.Root, string, string) error { return failure } }},
		{"link", false, func(d *fsDeps) { d.link = func(*os.Root, string, string) error { return failure } }},
		{"cleanup", false, func(d *fsDeps) { d.remove = func(*os.Root, string) error { return failure } }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer closeRoot(dir)
			if err := dir.WriteFile("target", []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			deps := defaultFSDeps()
			tc.fail(&deps)
			err = atomicWriteFileWithDeps(dir, "target", []byte("replacement"), 0o600, tc.overwrite, deps)
			if !errors.Is(err, failure) {
				t.Fatal("expected the filesystem failure to reach the caller", err)
			}
			if data, err := dir.ReadFile("target"); err != nil || string(data) != "original" {
				t.Fatal("failed write changed the previous file", err)
			}
		})
	}
}
