package cli

import (
	"slices"
	"strings"
)

const Version = "0.2.0"

type commandSpec struct {
	Description string   `json:"description"`
	Flags       []string `json:"flags"`
	Example     string   `json:"example"`
}

var descriptions = map[string]string{
	"manifest":          "Use a manifest (default gpcli.json). Use - for stdin, or stdout with init.",
	"package":           "Android application ID, e.g. com.example.app.",
	"artifact":          "Existing .aab or .apk. Use a signed release build for Play tracks.",
	"brief":             "Localized store copy and facts as JSON, or - for stdin.",
	"assets":            "Directory of prepared images grouped by language and image type.",
	"language":          "Locale for the supplied copy or image files, e.g. ko-KR.",
	"title":             "App name for --language, up to 30 characters.",
	"short-description": "Short store text, up to 80 characters.",
	"full-description":  "Full store text, up to 4000 characters.",
	"video":             "YouTube URL for the selected listing.",
	"release-notes":     "What's new for this version and locale, up to 500 characters.",
	"review":            "Request review on commit (submit, default) or defer submission (defer).",
	"prepare-images":    "Opt in to image format conversion and resizing.",
	"metadata-only":     "Skip build discovery in init.",
	"default-language":  "Default locale, e.g. ko-KR.",
	"contact-email":     "Public support email.",
	"developer-id":      "Play Console developer account ID, as digits.",
	"service-account":   "Dedicated publisher service account email.",
	"provision-cloud":   "Enable Play and IAM APIs and create or reuse the identity in an existing project.",
	"grant-content":     "Include the app content permission for Data safety.",
	"track":             "Play track ID. Releases default to internal. Status defaults to production without a manifest.",
	"status":            "Release status (draft by default, completed, inProgress or halted).",
	"version-code":      "Promote an existing Play version or filter status by version.",
	"user-fraction":     "Staged rollout share strictly between 0 and 1, e.g. 0.05.",
	"type":              "Play image type, e.g. icon, featureGraphic, phoneScreenshots.",
	"file":              "Prepared image. Repeat in display order for a screenshot set.",
	"out":               "New output file. inspect --out - returns a metadata manifest on stdout.",
	"online":            "Check Google authentication and, if given a package, read its track.",
	"images":            "Include image metadata for all languages (8 requests per locale).",
	"artifacts":         "Include AAB and APK metadata.",
	"testers":           "Read the Google Groups for this track.",
	"countries":         "Read country availability for this track.",
	"csv":               "Reviewed Play Data safety CSV or - for stdin.",
	"dry-run":           "Preview locally without credentials, an edit or a network request.",
	"expect":            "Require this planId before contacting Google.",
	"expect-diff":       "Require this diffId before staging changes.",
	"confirm":           "Authorize a write by specifying the exact package name.",
	"allow-production":  "Authorize a production track change.",
	"allow-replace":     "Allow image replacement, tester removal or replacement of an existing release.",
	"json":              "Write one JSON result to stdout. Default when piped.",
	"pretty":            "Write indented JSON.",
	"text":              "Display a human-readable result. Default on a terminal.",
	"help":              "Show command help.",
	"all":               "Include every command and reference topic in one offline document.",
	"version":           "Print the installed version.",
}

const sourceFlags = "package artifact assets brief language title short-description full-description video type file prepare-images default-language contact-email track status version-code user-fraction release-notes review"
const planFlags = "manifest " + sourceFlags + " expect"

var globalFlags = strings.Fields("json pretty text help version")
var switches = strings.Fields("metadata-only prepare-images provision-cloud grant-content online images artifacts dry-run allow-production allow-replace all json pretty text help version")

func spec(desc, flags, example string) commandSpec {
	return commandSpec{desc, strings.Fields(flags), "gpcli " + example}
}

var commands = map[string]commandSpec{
	"help":        spec("Show a command, workflow or reference topic.", "all", "help publish"),
	"version":     spec("Show the installed version.", "", "version"),
	"guide":       spec("Read the embedded workflow for agents.", "", "guide"),
	"schema":      spec("Print the manifest or brief JSON Schema.", "", "schema manifest"),
	"doctor":      spec("Check setup and optionally verify access without opening an edit.", "online package track manifest", "doctor --online --package com.example.app --track internal"),
	"setup":       spec("Preview or grant app-specific publisher access as an administrator.", "manifest developer-id service-account provision-cloud grant-content dry-run confirm expect allow-production", "setup --developer-id 1234567890123456789 --service-account gpcli-agent@my-project.iam.gserviceaccount.com --dry-run"),
	"artifact":    spec("Inspect a compiled Android manifest, signing markers and digest locally.", "artifact", "artifact --artifact app-release.aab"),
	"compose":     spec("Format localized listings and release notes from a brief.", "brief", "compose --brief brief.json"),
	"image":       spec("Check a prepared store image. Use --out for a converted preview.", "type file out", "image --type phoneScreenshots --file 01.png"),
	"init":        spec("Create a manifest. An existing manifest is never overwritten.", "manifest metadata-only "+sourceFlags, "init --artifact app-release.aab --brief brief.json --assets store"),
	"plan":        spec("Check a manifest or explicit files locally without credentials.", planFlags, "plan --package com.example.app --assets store"),
	"status":      spec("Read release and review states without opening an edit.", "package track manifest version-code", "status --package com.example.app --track internal"),
	"inspect":     spec("Read current Play data in a temporary edit. Optionally export store text.", "package manifest images artifacts testers countries out", "inspect --package com.example.app --images"),
	"diff":        spec("Preview the changes against Play without uploads or a commit.", planFlags, "diff --package com.example.app --assets store"),
	"validate":    spec("Stage actual uploads, ask Play to validate, and discard the edit.", planFlags+" expect-diff", "validate -m gpcli.json"),
	"publish":     spec("Compare, upload, validate and commit once. Use --dry-run for a local preview.", planFlags+" expect-diff dry-run confirm allow-production allow-replace", "publish --package com.example.app --assets store --dry-run"),
	"share":       spec("Upload a build to Internal App Sharing outside a Play edit.", "artifact package dry-run expect confirm", "share --artifact demo.aab --dry-run"),
	"data-safety": spec("Submit an owner-reviewed Data safety CSV outside a Play edit.", "package csv dry-run expect confirm", "data-safety --package com.example.app --csv data-safety.csv --dry-run"),
}

type args struct {
	command, sub string
	flags        map[string]string
	files        []string
}

func (o args) has(k string) bool       { _, ok := o.flags[k]; return ok }
func (o args) any(keys ...string) bool { return slices.ContainsFunc(keys, o.has) }
func (o args) direct() bool            { return o.any(strings.Fields(sourceFlags)...) }
func (o args) file() string            { return valueOr(o.flags["manifest"], "gpcli.json") }
func (o args) usage(msg string) *cliError {
	topic := []string{"help"}
	if o.command != "" && o.command != "help" {
		topic = append(topic, o.command)
	}
	return failure(exitInput, "USAGE", msg, "Run gpcli "+strings.Join(topic, " ")+".").with("helpArgv", append(topic, "--json"))
}

func parse(argv []string) (args, error) {
	o := args{flags: map[string]string{}}
	var positional []string
	for i := 0; i < len(argv); i++ {
		word := argv[i]
		if !strings.HasPrefix(word, "-") || word == "-" {
			if _, ok := commands[word]; ok && len(positional) == 0 {
				o.command = word
			}
			positional = append(positional, word)
			continue
		}
		flag, val, set := strings.Cut(word, "=")
		if !strings.HasPrefix(flag, "--") {
			for key, alias := range flagAliases {
				if alias == flag {
					flag = "--" + key
					break
				}
			}
		}
		if !strings.HasPrefix(flag, "--") {
			return o, o.usage("Unknown option.")
		}
		name := flag[2:]
		if _, ok := descriptions[name]; !ok {
			return o, o.usage("Unknown option.")
		}
		if o.has(name) && name != "file" {
			return o, o.usage("Duplicate --" + name + ".")
		}
		if slices.Contains(switches, name) {
			if set {
				return o, o.usage("--" + name + " takes no value.")
			}
			val = "true"
		} else if !set {
			i++
			if i == len(argv) || (strings.HasPrefix(argv[i], "-") && argv[i] != "-") {
				return o, o.usage("Missing value for --" + name + ".")
			}
			val = argv[i]
		}
		multiline := name == "full-description" || name == "release-notes"
		if strings.TrimSpace(val) == "" || strings.ContainsRune(val, 0) || (!multiline && strings.ContainsAny(val, "\r\n")) {
			return o, o.usage("Invalid value for --" + name + ".")
		}
		if name == "file" {
			o.files = append(o.files, val)
		}
		o.flags[name] = val
	}
	o.command = "help"
	if len(positional) > 0 {
		if _, ok := commands[positional[0]]; !ok {
			return o, o.usage("Unknown command.")
		}
		o.command = positional[0]
	}
	if len(positional) > 1 {
		if len(positional) > 2 || (o.command != "help" && o.command != "schema") {
			return o, o.usage("Unexpected positional argument.")
		}
		o.sub = positional[1]
	}
	for _, f := range sorted(o.flags) {
		if !slices.Contains(globalFlags, f) && !slices.Contains(commands[o.command].Flags, f) {
			return o, o.usage("Unexpected --" + f + " for " + o.command + ".")
		}
	}
	if o.has("text") && o.any("json", "pretty") {
		return o, o.usage("Choose --text or JSON output.")
	}
	if o.has("version") {
		o.command = "version"
		return o, nil
	}
	if o.has("help") && o.command != "help" {
		o.sub = o.command
		o.command = "help"
	}
	if _, ok := commands[o.sub]; o.command == "help" && o.sub != "" && !ok && !isTopic(o.sub) {
		return o, o.usage("Unknown help command or topic.")
	}
	if o.command == "help" && o.sub != "" && o.has("all") {
		return o, o.usage("Choose a single command or topic, or use --all.")
	}
	if o.command == "help" {
		return o, nil
	}
	if o.command == "schema" && o.sub != "" && o.sub != "manifest" && o.sub != "brief" {
		return o, o.usage("Choose schema manifest or schema brief.")
	}
	for _, key := range sorted(o.flags) {
		spec := option(o.command, key)
		for _, other := range spec.Conflicts {
			if o.has(other) {
				return o, o.usage("Choose --" + key + " or --" + other + ". Do not combine them.")
			}
		}
		for _, other := range spec.Requires {
			if !o.has(other) {
				return o, o.usage("--" + key + " requires --" + other + ".")
			}
		}
		if len(spec.RequiresAny) > 0 && !o.any(spec.RequiresAny...) {
			return o, o.usage("--" + key + " requires one of --" + strings.Join(spec.RequiresAny, ", --") + ".")
		}
		if key == "file" && len(o.files) > 1 && !spec.Repeatable {
			return o, o.usage("Check one --file at a time.")
		}
	}
	for _, key := range requiredFlags[o.command] {
		if !o.has(key) {
			return o, o.usage("Missing --" + key + ".")
		}
	}
	return o, nil
}
