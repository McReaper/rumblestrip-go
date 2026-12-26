// Package atomicfile writes a file whole or not at all: no reader, and no
// crash, ever finds half of it under its name.
package atomicfile

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
)

// Create writes data to a new file, name in root, which only its owner may
// read. It refuses a name that exists with an error wrapping fs.ErrExist.
//
// WHY: data goes to a temporary file in the same directory, synced to disk,
// then linked to its name, and the directory synced. A link is atomic like
// a rename, and unlike one it never replaces a file, even when two writers
// race for the same name. A file system without hard links (FAT, some
// shares), whose link fails as unsupported or not permitted, gets the file
// created in place, exclusively: it still never replaces one, though a
// crash may leave half of it. Any other failure to link is returned. Once the file is in
// place, a temporary file that won't go, one a scanner holds say, is no
// failure: a retry would only find the name taken.
func Create(root *os.Root, name string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+"."+rand.Text()+".tmp")
	if err := write(root, tmp, data); err != nil {
		return err
	}
	err := root.Link(tmp, name)
	rerr := root.Remove(tmp)
	if isAny(err, errors.ErrUnsupported, fs.ErrPermission) {
		err = write(root, name, data)
	}
	if err != nil {
		return errors.Join(err, rerr)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	return syncDir(root, filepath.Dir(name))
}

// WHY: what write fails to finish, it removes, so no half file stays.
func write(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

// WHY: the directory's sync makes the new name survive a crash. Windows
// can't sync a directory, and a file system that can't says so as
// unsupported or invalid: the file is in place all the same.
func syncDir(root *os.Root, dir string) error {
	d, err := root.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if isAny(err, errors.ErrUnsupported, syscall.EINVAL) {
		err = nil
	}
	return errors.Join(err, d.Close())
}

func isAny(err error, targets ...error) bool {
	return slices.ContainsFunc(targets, func(t error) bool { return errors.Is(err, t) })
}
