package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/sepiro2000/gpcli/internal/cli"
)

// The installed binary must provide discovery and local planning from any
// project without the repository, a network connection or external programs.
func TestStandaloneResources(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", "")
	t.Setenv("GPCLI_ACCESS_TOKEN", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "missing.json")
	for _, args := range [][]string{
		{"help", "--all", "--json"}, {"guide", "--json"}, {"schema", "manifest", "--json"}, {"schema", "brief", "--json"},
		{"plan", "--package", "com.example.app", "--language", "ko-KR", "--title", "산책 노트", "--json"},
	} {
		var out, stderr bytes.Buffer
		app := cli.App{In: bytes.NewReader(nil), Out: &out, ErrOut: &stderr, Files: resources}
		if rc := app.Run(t.Context(), args); rc != 0 || stderr.Len() != 0 {
			t.Fatalf("%q exited %d\n%s\n%s", args, rc, &out, &stderr)
		}
		var envelope struct {
			OK      bool                       `json:"ok"`
			Command string                     `json:"command"`
			Data    map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(out.Bytes(), &envelope); err != nil || !envelope.OK || envelope.Command != args[0] || len(envelope.Data) == 0 {
			t.Fatalf("invalid result for %q", args)
		}
	}
	files, err := os.ReadDir(".")
	if err != nil || len(files) > 0 {
		t.Fatal("offline discovery or plan wrote local files")
	}
}
