package cli

import (
	"slices"
	"strings"
)

// Parser requirements, options, terminal help and agent discovery use the
// same names. Command-specific metadata only describes flags the parser accepts.
var requiredFlags = map[string][]string{
	"image": {"type", "file"}, "compose": {"brief"}, "artifact": {"artifact"}, "share": {"artifact"},
	"setup": {"developer-id", "service-account"}, "data-safety": {"package", "csv"},
}

var flagAliases = map[string]string{"manifest": "-m", "help": "-h", "version": "-v"}
var valueNames = map[string]string{
	"manifest": "FILE", "package": "PACKAGE", "artifact": "AAB_OR_APK", "brief": "FILE", "assets": "DIR",
	"language": "LOCALE", "default-language": "LOCALE", "contact-email": "EMAIL", "title": "TEXT",
	"short-description": "TEXT", "full-description": "TEXT", "video": "URL", "release-notes": "TEXT",
	"review": "MODE", "developer-id": "ID", "service-account": "EMAIL", "track": "TRACK",
	"status": "STATUS", "version-code": "CODE", "user-fraction": "FRACTION", "type": "TYPE",
	"file": "FILE", "out": "FILE", "testers": "TRACK", "countries": "TRACK", "csv": "FILE",
	"expect": "PLAN_ID", "expect-diff": "DIFF_ID", "confirm": "PACKAGE",
}

var flagGroups = []struct {
	label string
	keys  []string
}{
	{"Inputs", strings.Fields("manifest package artifact brief assets metadata-only")},
	{"Store listing", strings.Fields("language title short-description full-description video type file prepare-images default-language contact-email")},
	{"Release", strings.Fields("track version-code status user-fraction release-notes review")},
	{"Selection and output", strings.Fields("online images artifacts testers countries out all")},
	{"Administration", strings.Fields("developer-id service-account provision-cloud grant-content csv")},
	{"Review and authorization", strings.Fields("dry-run expect expect-diff confirm allow-production allow-replace")},
	{"Global options", globalFlags},
}

type optionSpec struct {
	Type             string            `json:"type"`
	Description      string            `json:"description"`
	Value            string            `json:"valueName,omitempty"`
	Alias            string            `json:"alias,omitempty"`
	Required         bool              `json:"required"`
	RequiredForWrite bool              `json:"requiredForWrite,omitempty"`
	Repeatable       bool              `json:"repeatable,omitempty"`
	Stdin            bool              `json:"acceptsStdin,omitempty"`
	Default          string            `json:"default,omitempty"`
	Choices          []string          `json:"choices,omitempty"`
	Requires         []string          `json:"requires,omitempty"`
	RequiresAny      []string          `json:"requiresAny,omitempty"`
	RequiredWhen     map[string]string `json:"requiredWhen,omitempty"`
	Conflicts        []string          `json:"conflictsWith,omitempty"`
}

func option(command, key string) optionSpec {
	o := optionSpec{
		Type: "string", Description: descriptions[key], Value: valueNames[key], Alias: flagAliases[key],
		Required: slices.Contains(requiredFlags[command], key),
	}
	if slices.Contains(switches, key) {
		o.Type = "boolean"
	}
	direct := slices.Contains(commands[command].Flags, "assets")
	switch key {
	case "manifest":
		o.Stdin = command != "init"
		if command != "doctor" {
			o.Default = "gpcli.json"
		}
		if command == "init" {
			o.Description = "Create a new file. Use - for stdout."
		}
		if command == "doctor" {
			o.Description = "Read the package and optional track from a manifest. Use - for stdin."
		}
	case "brief", "csv":
		o.Stdin = true
	case "prepare-images":
		o.RequiresAny = []string{"assets", "file"}
	case "language":
		o.RequiresAny = []string{"title", "short-description", "full-description", "video", "release-notes", "file"}
	case "user-fraction":
		o.RequiredWhen = map[string]string{"status": "inProgress"}
	case "type":
		o.Choices = imageTypes
		if direct {
			o.Requires = []string{"language", "file"}
		}
	case "file":
		if command == "image" {
			o.Description = "One local image to inspect. With --out, convert a copy."
		}
		if direct {
			o.Requires = []string{"language", "type"}
			o.Repeatable = true
		}
	case "title", "short-description", "full-description", "video", "release-notes":
		o.Requires = []string{"language"}
	case "status":
		o.Choices = []string{"draft", "completed", "inProgress", "halted"}
		o.Default = "draft"
	case "review":
		o.Choices = []string{"submit", "defer"}
		o.Default = "submit"
	case "track":
		if direct {
			o.Default = "internal"
			o.Description = "Target Play track ID for a release."
		} else {
			o.Description = "Track ID. Defaults to the manifest release track or production."
		}
	case "out":
		if command == "image" {
			o.Description = "Save a converted preview as a new .png or .jpg file."
		}
	case "confirm":
		o.RequiredForWrite = true
	case "expect":
		o.RequiredForWrite = command == "setup" || command == "data-safety"
	case "allow-production":
		if command == "setup" {
			o.Description = "Authorize granting production publishing access."
		}
	}
	pairs := [][]string{{"text", "json"}, {"text", "pretty"}, {"artifact", "version-code"}, {"assets", "file"}, {"assets", "type"}}
	if direct {
		for _, flag := range strings.Fields("title short-description full-description video release-notes") {
			pairs = append(pairs, []string{"brief", flag})
		}
		if command == "init" {
			for _, flag := range strings.Fields("artifact version-code status track user-fraction release-notes") {
				pairs = append(pairs, []string{"metadata-only", flag})
			}
		} else {
			for _, flag := range strings.Fields(sourceFlags) {
				pairs = append(pairs, []string{"manifest", flag})
			}
		}
	} else if command == "status" || command == "doctor" || command == "inspect" {
		pairs = append(pairs, []string{"package", "manifest"})
	}
	for _, flag := range strings.Fields("confirm allow-replace allow-production expect-diff") {
		pairs = append(pairs, []string{"dry-run", flag})
	}
	for _, pair := range pairs {
		if !slices.Contains(pair, key) {
			continue
		}
		other := pair[0]
		if other == key {
			other = pair[1]
		}
		if slices.Contains(commands[command].Flags, other) || slices.Contains(globalFlags, other) {
			o.Conflicts = append(o.Conflicts, other)
		}
	}
	return o
}

type effects struct {
	Network   string `json:"network"`
	OpensEdit bool   `json:"opensEdit"`
	Uploads   bool   `json:"mayUpload"`
	Commit    bool   `json:"mayCommit"`
	Direct    bool   `json:"writesOutsideEdit"`
	Local     bool   `json:"mayCreateFile"`
}

func commandEffects(name string) effects {
	e := effects{Network: "never"}
	switch name {
	case "init", "image":
		e.Local = true
	case "doctor":
		e.Network = "withOnline"
	case "status":
		e.Network = "always"
	case "inspect", "diff", "validate":
		e.Network = "always"
		e.Local = name == "inspect"
		e.OpensEdit = true
		e.Uploads = name == "validate"
	case "publish":
		e.Network = "unlessDryRun"
		e.OpensEdit = true
		e.Uploads = true
		e.Commit = true
	case "setup", "share", "data-safety":
		e.Network = "unlessDryRun"
		e.Direct = true
		e.Uploads = name != "setup"
	}
	return e
}

type commandInfo struct {
	commandSpec
	Required []string `json:"requiredFlags"`
	Effects  effects  `json:"effects"`
	*manual
}

type manual struct {
	Usage    []string          `json:"synopsis"`
	Effect   string            `json:"behavior"`
	Rules    []string          `json:"rules"`
	Output   map[string]string `json:"resultFields"`
	States   []string          `json:"states,omitempty"`
	Examples []example         `json:"examples"`
	See      []string          `json:"seeAlso"`
}

type example struct {
	Purpose string   `json:"purpose"`
	Command string   `json:"command"`
	Args    []string `json:"argv"`
	Write   bool     `json:"remoteWrite"`
}

func sample(purpose string, argv ...string) example {
	// argv is suitable for a subprocess without shell interpolation. Do not
	// execute text returned by Google or implicitly accept any write flags.
	line := "gpcli"
	for _, word := range argv {
		if strings.ContainsAny(word, " \n\t'") {
			word = "'" + strings.ReplaceAll(word, "'", "'\"'\"'") + "'"
		}
		line += " " + word
	}
	e := commandEffects(argv[0])
	return example{purpose, line, argv, (e.Commit || e.Direct || e.Uploads) && !slices.Contains(argv, "--dry-run")}
}

func info(name string, detailed bool) commandInfo {
	c := commandInfo{commandSpec: commands[name], Effects: commandEffects(name), Required: append([]string{}, requiredFlags[name]...)}
	if detailed {
		m := commandManual(name)
		c.manual = &m
	}
	return c
}

const authNote = "Use trusted Application Default Credentials or GPCLI_ACCESS_TOKEN for Google Play. Keep credentials out of arguments and input files."
const safetyNote = "Store changes affect all tracks. Serialize commands that open edits. A commit can still require review or managed publishing."

var exitCodes = object{"success": 0, "input": exitInput, "auth": exitAuth, "conflict": exitConflict, "api": exitAPI, "transient": exitTransient, "uncertain": exitUnknown, "internal": exitInternal, "interrupted": exitInterrupted}

func help(name string, all bool) object {
	detailed := name != "" || all
	selected := map[string]commandInfo{}
	for _, id := range sorted(commands) {
		if name == "" || name == id {
			selected[id] = info(id, detailed)
		}
	}
	topics := map[string]topic{}
	for id, t := range helpTopics {
		if name != "" && name != id {
			continue
		}
		if !detailed {
			t.Sections = nil
		}
		topics[id] = t
	}
	options := map[string]optionSpec{}
	keys := sorted(descriptions)
	usage := "gpcli <command> [options]"
	if name != "" {
		keys = globalFlags
		if cmd, ok := selected[name]; ok {
			keys = slices.Concat(cmd.Flags, globalFlags)
			usage = cmd.Usage[0]
		} else {
			usage = "gpcli help " + name
		}
	}
	for _, key := range keys {
		options["--"+key] = option(name, key)
	}
	result := object{
		"version": Version, "usage": usage, "commands": selected, "options": options, "globalFlags": globalFlags,
		"topics": topics, "exitCodes": exitCodes, "auth": authNote, "safety": safetyNote,
		"discovery": "Use gpcli help COMMAND --json or gpcli help TOPIC --json. Use gpcli help --all --json to get all command manuals and topics. Flag references omit the -- prefix.",
		"output":    object{"schemaVersion": 1, "terminal": "text", "pipe": "json", "success": "ok, schemaVersion, command, data", "failure": "ok, schemaVersion, command when known, error {code, message, retryable, hint?, details?}"},
	}
	if name != "" {
		result["subject"] = name
	}
	if all {
		byCommand := map[string]map[string]optionSpec{}
		for id, cmd := range selected {
			opts := map[string]optionSpec{}
			for _, key := range cmd.Flags {
				opts["--"+key] = option(id, key)
			}
			byCommand[id] = opts
		}
		result["commandOptions"] = byCommand
	}
	return result
}
