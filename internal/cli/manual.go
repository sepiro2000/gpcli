package cli

import "strings"

const examplePackage = "com.example.app"

var examplePurpose = map[string]string{
	"doctor":      "Check read access to internal test releases.",
	"setup":       "Preview the app permissions required by gpcli.json.",
	"image":       "Validate a prepared phone screenshot without modifying it.",
	"plan":        "Check a store asset directory offline.",
	"diff":        "Review store image changes without uploading.",
	"publish":     "Preview a directory of screenshots and graphics offline.",
	"share":       "Inspect the build locally before sharing.",
	"data-safety": "Check the CSV locally before submitting.",
}

func commandManual(name string) manual {
	s := commands[name]
	m := manual{
		Usage:    []string{"gpcli " + name + " [options]"},
		Output:   map[string]string{},
		Rules:    []string{},
		Examples: []example{sample(valueOr(examplePurpose[name], s.Description), strings.Fields(strings.TrimPrefix(s.Example, "gpcli "))...)},
	}
	switch name {
	case "help":
		m.Usage = []string{"gpcli help [COMMAND | TOPIC] [--json]", "gpcli help --all [--json]", "gpcli COMMAND --help"}
		m.Effect = "Offline. Read the installed command contract, including the rules for commands that write to Google."
		m.Rules = []string{
			"Start with help --json. Ask for a single name to load only its detailed manual.",
			"Flag names in arrays omit the leading --. The options map uses their full spelling.",
			"Examples include argv without the executable. Replace uppercase placeholders and review the target before running any example.",
		}
		m.Output = map[string]string{
			"commands":       "Command names, accepted flags, required flags, examples and side effects.",
			"options":        "Value types, choices, defaults, aliases, dependencies and conflicts for this selection.",
			"commandOptions": "Per-command option metadata in --all output.",
			"topics":         "Reference topics with sections when selected.",
			"exitCodes":      "Stable process exit codes.",
		}
		m.Examples = append(m.Examples, sample("Load every command and topic.", "help", "--all", "--json"), sample("Find the response to a failed commit.", "help", "errors", "--json"))
		m.See = []string{"workflow", "json", "guide"}
	case "version":
		m.Usage = []string{"gpcli version", "gpcli --version"}
		m.Effect = "Offline. Print the executable version."
		m.Rules = []string{"Use the envelope schemaVersion to interpret JSON. The executable version changes independently."}
		m.Output["version"] = "Installed gpcli version."
		m.Examples = append(m.Examples, sample("Check a tool installation.", "version", "--json"))
		m.See = []string{"help", "json"}
	case "guide":
		m.Usage = []string{"gpcli guide [--text | --json]"}
		m.Effect = "Offline. Read the workflow bundled with this executable."
		m.Rules = []string{
			"Use --text to read Markdown in a terminal or write the workflow to a file.",
			"Read the local project instructions and the operator's scope before acting.",
		}
		m.Output = map[string]string{
			"markdown": "Complete agent workflow.",
			"path":     "Embedded resource identifier. Use markdown to read the contents.",
		}
		m.Examples = append(m.Examples, sample("Load the guide into an agent.", "guide", "--json"))
		m.See = []string{"workflow", "json", "errors"}
	case "schema":
		m.Usage = []string{"gpcli schema [manifest | brief] [--text | --json]"}
		m.Effect = "Offline. Return a bundled JSON Schema, defaulting to manifest."
		m.Rules = []string{
			"Choose manifest for publishing and brief for localized copy. Use --text for a standalone schema, including when redirected.",
			"Run plan or compose to check additional semantic rules, referenced files and copy limits.",
		}
		m.Output["$schema"] = "JSON Schema dialect. The data object itself is the schema."
		m.Examples = append(m.Examples, sample("Read the brief schema with an agent.", "schema", "brief", "--json"), sample("Produce a standalone JSON Schema.", "schema", "manifest", "--text"))
		m.See = []string{"manifest", "compose", "plan"}
	case "doctor":
		m.Usage = []string{"gpcli doctor [--online] [--package PACKAGE | -m FILE] [--track TRACK]"}
		m.Effect = "Offline checklist by default. With --online, obtains credentials and optionally queries releases. Never opens an edit."
		m.Rules = []string{
			"No implicit manifest lookup. Supply -m FILE to load a package and track.",
			"With --online alone only token availability is checked. With a package, gpcli verifies read access through releases.list.",
			"Check write permissions in a real edit. Complete app creation, the initial upload, legal consent and applicable declarations in Play Console.",
		}
		m.Output = map[string]string{
			"auth.source":   "Credential source name. The token is hidden.",
			"auth.verified": "not-checked, token-available or releases.list.",
			"manualChecks":  "Items and Google links for the app owner to review.",
			"track":         "Selected track or the resolved alias.",
		}
		m.Examples = append(m.Examples, sample("List prerequisites with no credentials.", "doctor", "--json"), sample("Verify read access for a manifest.", "doctor", "--online", "-m", "gpcli.json", "--json"))
		m.See = []string{"auth", "setup", "status"}
	case "artifact":
		m.Usage = []string{"gpcli artifact --artifact FILE.aab|FILE.apk"}
		m.Effect = "Offline. Read the existing Android archive and compute SHA-256 without writing to it."
		m.Rules = []string{
			"Build and sign in your Android project. Supply a release build for a track.",
			"A signing marker indicates metadata only. Google Play verifies signature validity and key ownership.",
			"Use the reported packageName to check the expected variant, and versionCode to select an existing Play version.",
		}
		m.Output = map[string]string{
			"packageName":   "Application ID read from the compiled Android manifest.",
			"versionCode":   "Decimal string. versionName is optional.",
			"targetSdk":     "Target SDK when present.",
			"permissions":   "Manifest permission names.",
			"debuggable":    "True for a debuggable build.",
			"signingMarker": "jar, apkSigningBlock or null.",
			"sha256":        "Digest of the local file.",
		}
		m.Examples = append(m.Examples, sample("Inspect an existing APK.", "artifact", "--artifact", "release.apk", "--json"))
		m.See = []string{"plan", "share", "releases"}
	case "compose":
		m.Usage = []string{"gpcli compose --brief FILE|-"}
		m.Effect = "Offline. Format facts supplied by a person or an agent. No remote text generation."
		m.Rules = []string{
			"For each locale provide title, summary and a nonempty features array. Optional keys are intro, closing, video and changes.",
			"Use strings or name and benefit pairs for features. Use one line per feature and change.",
			"The output limits are 30 characters for title, 80 for shortDescription, 4000 for fullDescription and 500 for each release note.",
			"Omit changes for a listing-only update. Use gpcli schema brief to inspect the complete input contract.",
		}
		m.Output = map[string]string{
			"listings":     "Map of locales to store copy. Put this at the manifest root.",
			"releaseNotes": "Map of locales to notes. Put this inside release. Direct --brief and init do this for you.",
		}
		m.Examples = append(m.Examples, sample("Read a UTF-8 brief from stdin.", "compose", "--brief", "-", "--json"))
		m.See = []string{"schema", "manifest", "init"}
	case "image":
		m.Usage = []string{"gpcli image --type TYPE --file INPUT [--out NEW_FILE]"}
		m.Effect = "Offline. Validate one prepared image. Only --out saves a new converted copy."
		m.Rules = []string{
			"Without --out the digest and dimensions describe the original bytes.",
			"Use PNG or JPEG. An optional converted preview also accepts still WebP, applies EXIF rotation, and center-crops fixed-size graphics. Screenshots keep their proportions.",
			"Save as .png unless gpcli requests .jpg for a large converted image. Check the final framing before uploading.",
			"Use plan, diff and publish with --language, --type and --file to send an image set.",
		}
		m.Output = map[string]string{
			"file":   "Original input path.",
			"width":  "Width in pixels.",
			"height": "Height in pixels.",
			"mime":   "Image content type.",
			"size":   "File length in bytes.",
			"sha256": "Digest of the checked or converted bytes.",
			"output": "Path written when --out was given.",
		}
		m.Examples = append(m.Examples, sample("Check an icon.", "image", "--type", "icon", "--file", "icon.png", "--json"), sample("Make a local preview.", "image", "--type", "featureGraphic", "--file", "art.webp", "--out", "preview.png"))
		m.See = []string{"images", "plan", "publish"}
	case "status":
		m.Usage = []string{"gpcli status [--package PACKAGE | -m FILE] [--track TRACK] [--version-code CODE]"}
		m.Effect = "Online read through releases.list. No edit or upload."
		m.Rules = []string{
			"Use --package or read the package from gpcli.json. An explicit --track overrides a manifest track. Otherwise the fallback is production.",
			"For a missing internal or qa track the other ID is tried only within the same form factor.",
			"Google returns up to 20 releases. An absent version is a successful query with found=false. Use inspect for the rollout fraction.",
		}
		m.Output = map[string]string{
			"track":                            "Actual queried ID. requestedTrack appears when an alias was used.",
			"found":                            "Only with --version-code. True when a matching active artifact was returned.",
			"releases[].releaseLifecycleState": "Google review or availability state. A commit alone does not prove availability.",
			"releases[].activeArtifacts":       "Versions included in the release.",
		}
		m.Examples = append(m.Examples, sample("Look up one version after publishing.", "status", "--package", examplePackage, "--track", "production", "--version-code", "42", "--json"))
		m.See = []string{"inspect", "releases", "auth"}
	case "inspect":
		m.Usage = []string{
			"gpcli inspect [--package PACKAGE | -m FILE] [--images] [--artifacts]",
			"gpcli inspect --package PACKAGE [--testers TRACK] [--countries TRACK] [--out FILE|-]",
		}
		m.Effect = "Online. Opens and discards a temporary edit. The optional export creates a local file."
		m.Rules = []string{
			"Serialize with other editors for this app. Use status when you only need release and review state.",
			"Without --package the target comes from -m FILE or gpcli.json. Local build and image files are not read.",
			"--out exports literal contact details and store text only. Keep only fields you intend to modify. Existing files are protected.",
			"Use --out - --text for standalone manifest JSON, or --out - --json for the full envelope.",
		}
		m.Output = map[string]string{
			"details":             "Store contact information and default locale.",
			"listings":            "Store copy by language.",
			"tracks":              "Current tracks and release settings.",
			"images":              "Image metadata with --images.",
			"bundles":             "Bundle metadata with --artifacts.",
			"apks":                "APK metadata with --artifacts.",
			"testers":             "Group settings with --testers.",
			"countryAvailability": "Country information with --countries.",
			"metadata.manifest":   "Editable store text and contact details when --out is set.",
			"metadata.planId":     "Local plan ID for the exported manifest.",
		}
		m.Examples = append(m.Examples, sample("Save the current copy.", "inspect", "--package", examplePackage, "--out", "store.json", "--json"), sample("Read groups and available countries.", "inspect", "-m", "gpcli.json", "--testers", "alpha", "--countries", "production"))
		m.See = []string{"status", "manifest", "diff"}
	case "init", "plan", "diff", "validate", "publish":
		return publishingManual(name, m)
	case "setup", "share", "data-safety":
		return administrativeManual(name, m)
	}
	return m
}
