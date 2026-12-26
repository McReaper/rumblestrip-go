// Package atomicfile writes a file whole or not at all: no reader, and no
// crash, ever finds half of it under its name.
package atomicfile

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

// Create writes data to a new file, name in root, which only its owner may
// read. It refuses a name that exists with an error wrapping fs.ErrExist,
// and leaves no other file behind.
//
// WHY: data goes to a temporary file in the same directory, synced to disk,
// then linked to its name. A link is atomic like a rename, and unlike one
// it never replaces a file, even when two writers race for the same name.
func Create(root *os.Root, name string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+"."+rand.Text()+".tmp")
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	err = errors.Join(werr, f.Sync(), f.Close())
	if err == nil {
		err = root.Link(tmp, name)
	}
	return errors.Join(err, root.Remove(tmp))
}
