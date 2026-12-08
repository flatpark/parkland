package spawnpayload

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"testing"
)

func TestFromTarball(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	add := func(h *tar.Header, body string) {
		h.Size = int64(len(body))
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	add(&tar.Header{Name: "bin/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	add(&tar.Header{Name: "bin/flatpark-spawn", Typeflag: tar.TypeReg, Mode: 0o755}, "x")
	add(&tar.Header{Name: "VERSION", Typeflag: tar.TypeReg, Mode: 0o644}, "0.4.0\n")
	tw.Close()
	zw.Close()
	p, err := FromTarball(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if Version(p) != "0.4.0" {
		t.Errorf("version %q", Version(p))
	}
	if st, err := fs.Stat(p, "bin/flatpark-spawn"); err != nil || st.Mode()&0o111 == 0 {
		t.Errorf("helper: %v %v", st, err)
	}
	if Version(Fake("1.2.3")) != "1.2.3" {
		t.Error("fake")
	}
}
