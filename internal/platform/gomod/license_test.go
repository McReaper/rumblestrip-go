package gomod_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
)

// WHY: a module proxy on disk serves each version as go mod download asks
// it: its info, its go.mod, and its zip.
type release struct {
	version string
	files   map[string]string
}

func publish(t *testing.T, proxy string, r release) {
	t.Helper()
	version, files := r.version, r.files
	dir := filepath.Join(proxy, "example.com", "lic", "@v")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for ext, data := range map[string]string{".info": `{"Version":"` + version + `"}`, ".mod": "module example.com/lic\n"} {
		if err := os.WriteFile(filepath.Join(dir, version+ext), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Create(filepath.Join(dir, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	files["go.mod"] = "module example.com/lic\n"
	for name, data := range files {
		w, err := z.Create("example.com/lic@" + version + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// WHY: a module names its license file in any case, and with an extension
// of its own: each is its license, not "no license found".
func TestLicenseFindsTheFileWhateverItsCase(t *testing.T) {
	proxy := t.TempDir()
	cases := map[string]map[string]string{
		"v1.0.0": {"License": "the text"},
		"v1.1.0": {"LICENSE.rst": "the text"},
		"v1.2.0": {"copying": "the text", "main.go": "package lic\n"},
		"v1.3.0": {"README.md": "no license"},
		"v1.4.0": {"license/MIT.txt": "another text", "LICENSE.md": "the text"},
	}
	for version, files := range cases {
		publish(t, proxy, release{version, files})
	}
	t.Chdir(t.TempDir())
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	for version, want := range map[string]string{"v1.0.0": "the text", "v1.1.0": "the text", "v1.2.0": "the text", "v1.3.0": "", "v1.4.0": "the text"} {
		got, err := gomod.License(t.Context(), "example.com/lic", version)
		if err != nil || got != want {
			t.Errorf("License(%s) = %q, %v; want %q", version, got, err, want)
		}
	}
}
