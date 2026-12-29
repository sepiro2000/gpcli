package cli

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Human output is derived from the same result as JSON so previews and error
// details agree across interactive terminals and automation.
type printer struct{ strings.Builder }

func (p *printer) line(format string, values ...any) { fmt.Fprintf(p, format+"\n", values...) }
func (p *printer) section(title string)              { p.line("\n%s", title) }
func (p *printer) field(label string, value any) {
	if value == nil || value == "" {
		return
	}
	p.line("  %s%s", pad(label, 16), strings.ReplaceAll(display(value), "\n", "\n                  "))
}

func display(v any) string {
	switch value := v.(type) {
	case nil:
		return "(unset)"
	case string:
		return value
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case []any:
		var parts []string
		for _, element := range value {
			parts = append(parts, display(element))
		}
		return valueOr(strings.Join(parts, ", "), "(none)")
	case object:
		var parts []string
		for _, key := range sorted(value) {
			parts = append(parts, key+" = "+display(value[key]))
		}
		return valueOr(strings.Join(parts, "\n"), "(none)")
	default:
		return fmt.Sprint(value)
	}
}

func nested(row object, key string) object { m, _ := row[key].(object); return m }
func items(row object, key string) []any   { list, _ := row[key].([]any); return list }
func rows(row object, key string) []object {
	rec, _ := records(row, key)
	return rec
}

func (p *printer) fields(row object, keys ...string) {
	for _, key := range keys {
		p.field(key, row[key])
	}
}

func (p *printer) namedFields(row object) { p.fields(row, sorted(row)...) }
func (p *printer) lines(values []any) {
	for _, v := range values {
		p.line("  %s", display(v))
	}
}

// Block terminal control sequences and directional overrides embedded in file
// names, store copy or Google error messages. JSON retains the actual values.
func safeText(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069) {
			return '�'
		}
		return r
	}, text)
}

func human(o args, r envelope) ([]byte, error) {
	var p printer
	if !r.OK {
		e := r.Error
		p.line("gpcli  %s  %s", e.Code, e.Message)
		details, err := fields(e.Details)
		if err == nil {
			for _, issue := range rows(details, "issues") {
				p.line("  %s  %s", str(issue, "path"), str(issue, "message"))
			}
			delete(details, "issues")
			delete(details, "helpArgv")
			p.namedFields(details)
		}
		if e.Hint != "" {
			p.line("\n%s", e.Hint)
		}
	} else {
		data, err := fields(r.Data)
		if err != nil {
			return nil, err
		}
		switch o.command {
		case "help":
			p.help(o.sub, o.has("all"))
		case "version":
			p.line("gpcli %s", Version)
		case "guide":
			p.WriteString(str(data, "markdown"))
		case "schema":
			return encode(data, true)
		case "init":
			if data["file"] == nil {
				return encode(data["manifest"], true)
			}
			p.line("Created %s", data["file"])
			m := nested(data, "manifest")
			p.field("Package", m["packageName"])
			p.field("Locales", strings.Join(sorted(nested(m, "listings")), ", "))
			p.fields(nested(m, "release"), "track", "status", "artifact", "versionCodes")
			p.lines(items(data, "warnings"))
		case "doctor":
			p.line("gpcli %s  %s", Version, str(data, "platform"))
			p.fields(data, "packageName", "track")
			p.fields(nested(data, "auth"), "source", "verified", "scope")
			p.section("Play Console checklist")
			for _, row := range rows(data, "manualChecks") {
				p.line("  [ ] %s", str(row, "task"))
			}
			p.line("\n%s", str(data, "note"))
		case "artifact":
			p.build(data)
		case "image":
			p.line("Image checked  %s", str(data, "file"))
			p.line("  %s   %s × %s px   %s bytes", str(data, "mime"), display(data["width"]), display(data["height"]), display(data["size"]))
			p.fields(data, "sha256", "output")
		case "compose":
			p.line("Store copy")
			p.listings(nested(data, "listings"))
			if notes := nested(data, "releaseNotes"); len(notes) > 0 {
				p.section("Release notes")
				p.namedFields(notes)
			}
		case "status":
			p.status(data)
		case "inspect":
			if o.flags["out"] == "-" {
				return encode(nested(data, "metadata")["manifest"], true)
			}
			p.inspect(data)
		default:
			p.operation(data)
		}
	}
	out := bytes.TrimRight([]byte(safeText(p.String())), "\n")
	return append(out, '\n'), nil
}

var helpGroups = []struct {
	label string
	names []string
}{
	{"Check your app", strings.Fields("doctor status inspect")},
	{"Prepare store changes", strings.Fields("init compose image artifact")},
	{"Publish", strings.Fields("plan diff validate publish")},
	{"Manage access and sharing", strings.Fields("setup share data-safety")},
	{"Reference", strings.Fields("help schema guide version")},
}
