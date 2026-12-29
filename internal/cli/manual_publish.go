package cli

import "strings"

func publishingManual(name string, m manual) manual {
	prefix := "gpcli " + name
	m.Usage = []string{
		prefix + " [-m FILE|-] [options]",
		prefix + " --package PACKAGE --language LOCALE --title TEXT [options]",
		prefix + " --package PACKAGE --language LOCALE --type TYPE --file FILE [--file FILE ...] [options]",
		prefix + " --package PACKAGE --assets DIR [options]",
		prefix + " --artifact FILE [--track TRACK] [--status STATUS] [options]",
		prefix + " --package PACKAGE --version-code CODE --track TRACK [options]",
	}
	m.Rules = []string{
		"Use gpcli.json, -m FILE, or -m - for stdin. Resolve file references relative to the manifest directory, or the working directory for stdin.",
		"Direct inputs start a new plan and ignore gpcli.json. Do not mix them with -m. Supply --package or let --artifact identify the package. Builds are never discovered by direct publishing.",
		"For one locale use --language with text fields or --type and --file. Repeat --file in final screenshot order. --assets reads locale directories. Use a manifest for multiple sets or testing groups.",
		"A new listing needs title, shortDescription and fullDescription. Store copy and images affect all tracks, including internal drafts.",
		"A release needs --artifact or --version-code. Defaults are internal and draft. For inProgress include --user-fraction between 0 and 1. Use an existing version to halt a rollout.",
	}
	m.Output = map[string]string{
		"packageName": "Target application ID.",
		"planId":      "SHA-256 of resolved inputs. Pin with --expect to reject changed files or settings.",
		"requires":    "Arguments for a real publish. Review the requested effects before adding flags.",
		"warnings":    "Items needing review, including app-wide changes.",
		"committed":   "True only after a matching commit response.",
	}
	if name == "init" {
		m.Usage = []string{
			"gpcli init [-m NEW_FILE|-] [--artifact FILE] [--brief FILE] [--assets DIR] [options]",
			"gpcli init --metadata-only --package PACKAGE [store inputs] [-m NEW_FILE|-]",
			"gpcli init --package PACKAGE --version-code CODE --track TRACK [options]",
		}
		m.Effect = "Offline. Creates gpcli.json or the chosen new file. Existing files are protected."
		m.Rules[0] = "Here -m selects the destination. Use -m - to avoid creating a file. With --text this prints standalone manifest JSON. With --json read data.manifest."
		m.Rules[1] = "Without --artifact, init looks for an existing release in common Gradle, Flutter and React Native output folders. It prefers AAB and rejects ambiguous matches. Use --metadata-only or --version-code to skip discovery."
		m.Rules = append(m.Rules, "With only --package and no build, init writes a template for app-release.aab. Resolve template warnings and run plan to check every local file.")
		m.Output = map[string]string{
			"file":     "New destination or null for stdout.",
			"manifest": "Schema version 1 inputs with relative file paths.",
			"warnings": "Template or preparation steps remaining.",
		}
		m.Examples = append(m.Examples, sample("Preview a metadata manifest without writing a file.", "init", "--metadata-only", "--package", examplePackage, "--language", "ko-KR", "--title", "산책 노트", "-m", "-", "--json"),
			sample("Prepare a 5% rollout for an existing version.", "init", "--package", examplePackage, "--version-code", "42", "--track", "production", "--status", "inProgress", "--user-fraction", "0.05", "-m", "rollout.json"))
		m.See = []string{"manifest", "images", "plan"}
		return m
	}
	if name == "plan" || name == "publish" {
		m.Output["listings"] = "Resolved store text by locale in a local plan."
		m.Output["images[].files"] = "Ordered file paths, dimensions, MIME types and SHA-256 values in a local plan."
		m.Output["release"] = "Target track, resolved version codes, selected build and debug files if supplied."
	}
	if name != "plan" {
		m.Rules = append(m.Rules, "Run one edit at a time for this app. A new edit can invalidate another editor's pending changes.")
		m.Output["diffId"] = "Digest of planId, ordered remote changes and track aliases. Pin with --expect-diff."
		m.Output["changes"] = "Ordered operations with target, before and after values. replace=true signals a guarded replacement."
		m.Output["trackAliases"] = "Requested IDs mapped to actual Play IDs when internal and qa differ."
		m.Output["editId"] = "Temporary Play edit identifier."
	}
	switch name {
	case "plan":
		m.Effect = "Offline. Reads inputs, checks content and computes the exact proposed plan. No credentials or edit."
		m.States = []string{"planned"}
		m.Examples = append(m.Examples,
			sample("Check a single localized title.", "plan", "--package", examplePackage, "--language", "ko-KR", "--title", "산책 노트", "--json"),
			sample("Preview two already captured screens.", "plan", "--package", examplePackage, "--language", "en-US", "--type", "phoneScreenshots", "--file", "first.png", "--file", "second.png", "--json"),
			sample("Inspect a release on disk.", "plan", "--artifact", "app-release.aab", "--track", "internal", "--status", "draft", "--json"),
			sample("Read the manifest from stdin.", "plan", "-m", "-", "--json"))
		m.See = []string{"diff", "manifest", "images", "releases"}
	case "diff":
		m.Effect = "Online preview. Reads Play in a temporary edit and then discards it. No media upload, validation or commit."
		m.States = []string{"previewed"}
		m.Rules = append(m.Rules, "Review each replacement, resolved track and version. An empty changes array means a matching publish will have nothing to commit.", "Use the returned planId and diffId with the same inputs on validate or publish. A changed diff requires another review.")
		m.Examples = append(m.Examples,
			sample("Compare the default manifest against Play.", "diff", "--json"),
			sample("Reject a locally changed plan before opening an edit.", "diff", "-m", "release.json", "--expect", "PLAN_ID", "--json"))
		m.See = []string{"workflow", "validate", "publish", "errors"}
	case "validate":
		m.Effect = "Online. Applies changes and uploads real files inside a temporary edit. Runs edits.validate, then discards the edit without committing."
		m.States = []string{"validated"}
		m.Rules = append(m.Rules, "Use plan for an offline check or diff to avoid uploads. A successful validation does not guarantee approval.", "Publish validates again before committing. A separate validation may duplicate uploads.")
		m.Examples = append(m.Examples, sample("Validate only the reviewed inputs and remote diff.", "validate", "-m", "release.json", "--expect", "PLAN_ID", "--expect-diff", "DIFF_ID", "--json"))
		m.See = []string{"diff", "publish", "errors"}
	case "publish":
		m.Usage[0] = "gpcli publish [-m FILE|-] (--dry-run | --confirm PACKAGE) [options]"
		for i := 1; i < len(m.Usage); i++ {
			m.Usage[i] = strings.Replace(m.Usage[i], "[options]", "(--dry-run | --confirm PACKAGE) [options]", 1)
		}
		m.Effect = "--dry-run is offline. A real publish compares against Play, uploads changed content, validates and commits once. An unchanged edit is discarded."
		m.States = []string{"planned", "unchanged", "committed"}
		m.Rules = append([]string{
			"Start with plan, then diff. Repeat exactly the same sources for publish. Pass --expect PLAN_ID and --expect-diff DIFF_ID from the reviewed result.",
			"A real write requires --confirm with the exact package. Production requires --allow-production. Removing groups, replacing an image set or replacing a pending release can require --allow-replace.",
			"If diff resolved a track alias, pin its diffId or switch to the actual track and review again. Never add flags just to silence a guard.",
			"With --dry-run omit --confirm, --expect-diff and --allow-* flags. --expect still checks local inputs.",
			"Exit 7 means the commit may have succeeded. Check status and Play Console before any retry.",
		}, m.Rules...)
		m.Examples = append(m.Examples,
			sample("Preview an internal draft offline.", "publish", "--artifact", "app-release.aab", "--track", "internal", "--status", "draft", "--dry-run", "--json"),
			sample("Commit reviewed changes from a manifest.", "publish", "-m", "release.json", "--confirm", examplePackage, "--expect", "PLAN_ID", "--expect-diff", "DIFF_ID", "--json"),
			sample("Replace one authorized screenshot set.", "publish", "--package", examplePackage, "--language", "ko-KR", "--type", "phoneScreenshots", "--file", "01.png", "--file", "02.png", "--confirm", examplePackage, "--allow-replace", "--expect-diff", "DIFF_ID", "--json"),
			sample("Start a reviewed 5% production rollout.", "publish", "--package", examplePackage, "--track", "production", "--version-code", "42", "--status", "inProgress", "--user-fraction", "0.05", "--confirm", examplePackage, "--allow-production", "--expect-diff", "DIFF_ID", "--json"))
		m.See = []string{"workflow", "diff", "status", "errors", "manifest", "releases"}
	}
	return m
}
