// Command release builds local, reproducible gpcli archives from the repo root.
// It never uploads packages or creates remote tags.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/sepiro2000/gpcli/internal/cli"
)

type entry struct {
	name string
	mode os.FileMode
	data []byte
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	const out = "dist"
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp("", "gpcli-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	notices, err := licenses()
	if err != nil {
		return err
	}
	common := []entry{{"THIRD_PARTY_NOTICES.txt", 0644, notices}}
	for _, name := range []string{
		"README.md", "docs/reference.md", "docs/setup.md", "examples/store.json", "examples/brief.json",
		"examples/rollout.json", "examples/ko-KR/full.txt", "schemas/manifest.schema.json", "schemas/brief.schema.json",
		"skills/gpcli/SKILL.md", "skills/gpcli/agents/openai.yaml",
	} {
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		common = append(common, entry{name, 0644, data})
	}
	var sums bytes.Buffer
	for _, platform := range []string{"darwin", "linux", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			name, ext := "gpcli", ".tar.gz"
			if platform == "windows" {
				name, ext = "gpcli.exe", ".zip"
			}
			binary := filepath.Join(scratch, name)
			archive := fmt.Sprintf("gpcli_%s_%s_%s%s", cli.Version, platform, arch, ext)
			fmt.Println("Building", archive)
			cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", binary, ".")
			cmd.Env = append(os.Environ(), "GOOS="+platform, "GOARCH="+arch, "CGO_ENABLED=0")
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return err
			}
			data, err := os.ReadFile(binary)
			if err != nil {
				return err
			}
			entries := append([]entry{{name, 0755, data}}, common...)
			var packed bytes.Buffer
			if ext == ".zip" {
				err = packZIP(&packed, entries)
			} else {
				err = packTar(&packed, entries)
			}
			if err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(out, archive), packed.Bytes(), 0644); err != nil {
				return err
			}
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(packed.Bytes()), archive)
		}
	}
	return os.WriteFile(filepath.Join(out, "SHA256SUMS"), sums.Bytes(), 0644)
}

// Include licenses for the runtime and modules used by the executable.
// Sort and deduplicate dependency records for stable archive contents.
func licenses() ([]byte, error) {
	var text bytes.Buffer
	cmd := exec.Command("go", "list", "-deps", "-f", `{{if and .Module (not .Module.Main)}}{{.Module.Path}} {{.Module.Version}}{{"\t"}}{{.Module.Dir}}{{end}}`, ".")
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	list := strings.Split(strings.TrimSpace(string(data)), "\n")
	list = append(list, runtime.Version()+"\t"+runtime.GOROOT())
	slices.Sort(list)
	for _, line := range slices.Compact(list) {
		label, dir, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		license, err := os.ReadFile(filepath.Join(dir, "LICENSE"))
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&text, "%s\n\n%s\n\n", label, bytes.TrimSpace(license))
	}
	return text.Bytes(), nil
}

func packZIP(w io.Writer, entries []entry) error {
	z := zip.NewWriter(w)
	for _, file := range entries {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)}
		header.SetMode(file.mode)
		dest, err := z.CreateHeader(header)
		if err != nil {
			return err
		}
		if _, err = dest.Write(file.data); err != nil {
			return err
		}
	}
	return z.Close()
}

func packTar(w io.Writer, entries []entry) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, file := range entries {
		h := &tar.Header{Name: file.name, Mode: int64(file.mode), Size: int64(len(file.data))}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(file.data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
