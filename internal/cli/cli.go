// Package cli contains the Google Play command dispatcher. All filesystem
// resources needed at runtime are embedded by the entry point.
package cli

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type App struct {
	Files                   fs.FS
	In                      io.Reader
	Out, ErrOut             io.Writer
	Terminal, InputTerminal bool

	schemas   map[string]*jsonschema.Schema
	transport http.RoundTripper
	pause     func(context.Context, time.Duration) error
}

type envelope struct {
	OK            bool      `json:"ok"`
	SchemaVersion int       `json:"schemaVersion"`
	Command       string    `json:"command,omitempty"`
	Data          any       `json:"data,omitempty"`
	Error         *cliError `json:"error,omitempty"`
}

// Run processes one invocation. A pipe always receives a single JSON envelope
// unless the caller explicitly selected human-readable output.
func (a *App) Run(ctx context.Context, argv []string) int {
	o, err := parse(argv)
	var data any
	if err == nil {
		if ctx.Err() != nil {
			err = interrupted()
		} else {
			data, err = a.dispatch(ctx, o)
		}
	}
	status := 0
	result := envelope{OK: err == nil, Command: o.command, SchemaVersion: 1}
	if err != nil {
		result.Error = asFailure(err)
		status = result.Error.exit
	} else {
		result.Data = data
	}
	jsonMode := slices.Contains(argv, "--json") || slices.Contains(argv, "--pretty") || (!a.Terminal && !slices.Contains(argv, "--text"))
	var buf []byte
	writer := a.Out
	if jsonMode {
		buf, err = encode(result, o.has("pretty"))
	} else {
		if !result.OK {
			writer = a.ErrOut
		}
		buf, err = human(o, result)
	}
	if err != nil {
		fmt.Fprintln(a.ErrOut, "gpcli could not format the result. Verify Play state before retrying.")
		return exitInternal
	}
	if _, err = writer.Write(buf); err != nil {
		return exitInternal
	}
	return status
}

func (a *App) dispatch(ctx context.Context, o args) (any, error) {
	f := o.flags
	if o.has("package") && !validPackage(f["package"]) {
		return nil, invalid("package", "Invalid Android package name.")
	}
	for _, k := range []string{"track", "testers", "countries"} {
		if o.has(k) && !validTrack(f[k]) {
			return nil, invalid(k, "Invalid track ID.")
		}
	}
	if o.has("version-code") && !validVersion(f["version-code"]) {
		return nil, invalid("version-code", "Use a version code from 1 through 2100000000.")
	}
	switch o.command {
	case "version":
		return object{"version": Version}, nil
	case "guide":
		const path = "skills/gpcli/SKILL.md"
		data, err := fs.ReadFile(a.Files, path)
		return object{"path": "embedded:" + path, "markdown": string(data)}, err
	case "help":
		return help(o.sub, o.has("all")), nil
	case "schema":
		return a.schema(valueOr(o.sub, "manifest"))
	case "compose":
		return a.compose(f["brief"])
	case "artifact":
		return inspectArtifact(".", f["artifact"], "", inspectOnly)
	case "image":
		return checkImage(o)
	case "init":
		return a.initManifest(o)
	case "plan", "diff", "validate", "publish":
		p, root, err := a.loadPlan(o)
		if err != nil {
			return nil, err
		}
		if o.command == "plan" || o.has("dry-run") {
			return struct {
				plan
				State     string `json:"state"`
				Committed bool   `json:"committed"`
			}{p, "planned", false}, nil
		}
		return a.runEdit(ctx, o, p, root)
	default:
		return a.console(ctx, o)
	}
}

func checkImage(o args) (any, error) {
	out := o.flags["out"]
	info, data, err := imageBytes(".", o.flags["type"], imageSource{File: o.flags["file"], Prepare: out != ""})
	if err != nil {
		return nil, err
	}
	if out != "" {
		ext := strings.ToLower(filepath.Ext(out))
		if (info.MIME == "image/png" && ext != ".png") || (info.MIME == "image/jpeg" && ext != ".jpg" && ext != ".jpeg") {
			return nil, invalid(out, "Choose an output extension for "+info.MIME+".")
		}
		if err := writeNew(out, data); err != nil {
			return nil, err
		}
	}
	return struct {
		plannedImage
		Output string `json:"output,omitempty"`
	}{info, out}, nil
}
