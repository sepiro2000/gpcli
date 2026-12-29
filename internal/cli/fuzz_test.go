package cli

import (
	"archive/zip"
	"io"
	"path/filepath"
	"testing"
)

// Real compiled manifests are corpus seeds. A malformed input must yield a
// normal validation failure and never panic while following encoded offsets.
func FuzzCompiledManifest(f *testing.F) {
	for name, path := range map[string]string{"test.apk": "AndroidManifest.xml", "test.aab": "base/manifest/AndroidManifest.xml"} {
		z, err := zip.OpenReader(filepath.Join("..", "..", "test", "fixtures", name))
		if err != nil {
			f.Fatal(err)
		}
		file, err := z.Open(path)
		if err != nil {
			f.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			f.Fatal(err)
		}
		file.Close()
		z.Close()
		f.Add(data)
	}
	f.Add([]byte{3, 0, 8, 0, 8, 0, 0, 0})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 128*1024 {
			return
		}
		for _, decode := range []func([]byte) ([]element, error){bundleElements, apkElements} {
			if el, err := decode(b); err == nil {
				_ = metadata(el, &artifact{})
			}
		}
	})
}

func FuzzMediaMetadata(f *testing.F) {
	f.Add([]byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00"))
	f.Add([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 128*1024 {
			return
		}
		if n := exifOrientation(b); n < 1 || n > 8 {
			t.Fatal(n)
		}
		for _, format := range []string{"png", "jpeg", "webp"} {
			if n, _, _ := imageMetadata(b, format); n < 1 || n > 8 {
				t.Fatal(n)
			}
		}
	})
}
