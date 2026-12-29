package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"testing"
)

func TestReleaseArchives(t *testing.T) {
	for _, platform := range []string{"unix", "windows"} {
		t.Run(platform, func(t *testing.T) {
			pack := packTar
			name := "gpcli"
			if platform == "windows" {
				pack = packZIP
				name += ".exe"
			}
			entries := []entry{{name, 0755, []byte("binary")}, {"docs/reference.md", 0644, []byte("guide")}}
			var first, second bytes.Buffer
			for _, dest := range []*bytes.Buffer{&first, &second} {
				if err := pack(dest, entries); err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(first.Bytes(), second.Bytes()) {
				t.Fatal("identical inputs produced different archives")
			}
			if platform == "windows" {
				r, err := zip.NewReader(bytes.NewReader(first.Bytes()), int64(first.Len()))
				if err != nil {
					t.Fatal(err)
				}
				if len(r.File) != len(entries) {
					t.Fatal("incorrect zip entry count")
				}
				for i, entry := range entries {
					f, err := r.File[i].Open()
					if err != nil {
						t.Fatal(err)
					}
					data, err := io.ReadAll(f)
					f.Close()
					if err != nil || !bytes.Equal(data, entry.data) || r.File[i].Name != entry.name {
						t.Fatalf("bad entry %s", entry.name)
					}
				}
				return
			}
			gz, err := gzip.NewReader(&first)
			if err != nil {
				t.Fatal(err)
			}
			defer gz.Close()
			tr := tar.NewReader(gz)
			for _, entry := range entries {
				h, err := tr.Next()
				if err != nil {
					t.Fatal(err)
				}
				data, err := io.ReadAll(tr)
				if err != nil || !bytes.Equal(data, entry.data) || h.Name != entry.name || h.Mode != int64(entry.mode) {
					t.Fatalf("bad entry %s", entry.name)
				}
			}
			if _, err := tr.Next(); err != io.EOF {
				t.Fatal("unexpected tar entry")
			}
		})
	}
}
