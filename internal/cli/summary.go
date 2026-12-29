package cli

import "strings"

func (p *printer) build(build object) {
	p.line("%s  %s", strings.ToUpper(str(build, "kind")), str(build, "file"))
	p.field("Package", build["packageName"])
	p.field("Version code", build["versionCode"])
	p.field("Version name", build["versionName"])
	p.field("Target SDK", build["targetSdk"])
	p.field("Debuggable", build["debuggable"])
	p.field("Signing marker", valueOr(str(build, "signingMarker"), "(none)"))
	p.field("Permissions", build["permissions"])
	p.field("SHA-256", build["sha256"])
}

func (p *printer) listings(listings object) {
	for _, lang := range sorted(listings) {
		p.section(lang)
		p.listing(nested(listings, lang))
	}
}

func (p *printer) listing(l object) {
	p.field("Title", l["title"])
	p.field("Short text", l["shortDescription"])
	p.field("Description", l["fullDescription"])
	p.field("Video", l["video"])
}

func (p *printer) status(d object) {
	p.line("%s  ·  %s", str(d, "packageName"), str(d, "track"))
	p.fields(d, "requestedTrack", "versionCode")
	releases := rows(d, "releases")
	if len(releases) == 0 {
		p.line("No matching releases returned by Google Play.")
		return
	}
	for _, r := range releases {
		var versions []string
		for _, v := range rows(r, "activeArtifacts") {
			versions = append(versions, versionString(v))
		}
		state := strings.TrimPrefix(str(r, "releaseLifecycleState"), "RELEASE_LIFECYCLE_STATE_")
		p.section(valueOr(strings.ReplaceAll(state, "_", " "), "Release"))
		p.field("Name", r["releaseName"])
		p.field("Version codes", strings.Join(versions, ", "))
	}
}

func (p *printer) inspect(d object) {
	p.line("Google Play  ·  %s", str(d, "packageName"))
	p.namedFields(nested(d, "details"))
	p.section("Tracks")
	for _, track := range rows(d, "tracks") {
		releases := rows(track, "releases")
		if len(releases) == 0 {
			p.field(str(track, "track"), "(empty)")
		}
		for _, v := range releases {
			p.line("  %-16s%-12s%s  %s", str(track, "track"), str(v, "status"), display(v["versionCodes"]), str(v, "name"))
		}
	}
	for _, row := range rows(d, "listings") {
		p.section(str(row, "language"))
		p.listing(row)
	}
	for _, set := range rows(d, "images") {
		p.line("  %s  %s  (%d images)", str(set, "language"), str(set, "type"), len(items(set, "images")))
		for _, img := range rows(set, "images") {
			p.line("    %s", valueOr(str(img, "url"), str(img, "sha256")))
		}
	}
	for _, kind := range []string{"bundles", "apks"} {
		for _, build := range rows(d, kind) {
			p.line("  %s  %s  %s", kind, versionString(build), valueOr(str(build, "sha256"), str(nested(build, "binary"), "sha256")))
		}
	}
	for _, name := range []string{"testers", "countryAvailability"} {
		if obj := nested(d, name); obj != nil {
			p.section(name)
			p.namedFields(obj)
		}
	}
	if exported := nested(d, "metadata"); exported != nil {
		p.section("Exported store metadata")
		p.fields(exported, "file", "planId")
	}
}

func (p *printer) localPlan(d object) {
	if contact := nested(d, "details"); len(contact) > 0 {
		p.section("App details")
		p.namedFields(contact)
	}
	p.listings(nested(d, "listings"))
	for _, set := range rows(d, "images") {
		p.section(str(set, "language") + "  ·  " + str(set, "type"))
		for i, file := range rows(set, "files") {
			note := ""
			if file["prepare"] == true {
				note = "  (converted)"
			}
			if ai, ok := file["aiGenerated"]; ok {
				note += "  aiGenerated=" + display(ai)
			}
			p.line("  %d. %s   %s × %s px%s", i+1, str(file, "file"), display(file["width"]), display(file["height"]), note)
		}
	}
	for _, track := range sorted(nested(d, "testing")) {
		p.section("Testing  ·  " + track)
		p.namedFields(nested(nested(d, "testing"), track))
	}
	if rel := nested(d, "release"); rel != nil {
		p.section("Release  ·  " + str(rel, "track"))
		body := nested(rel, "body")
		p.fields(body, "name", "status", "versionCodes", "userFraction", "inAppUpdatePriority", "countryTargeting")
		for _, note := range rows(body, "releaseNotes") {
			p.field(str(note, "language"), note["text"])
		}
		if build := nested(rel, "artifact"); build != nil {
			p.field("Build", build["file"])
			p.field("SHA-256", build["sha256"])
		}
		for _, kind := range []string{"mapping", "nativeSymbols"} {
			p.field(kind, nested(rel, kind)["file"])
		}
	}
}

func (p *printer) changes(d object) {
	changes := items(d, "changes")
	p.section("Changes")
	if len(changes) == 0 {
		p.line("  No changes needed.")
	}
	for _, v := range changes {
		c, ok := v.(object)
		if !ok {
			p.line("  %s", display(v))
			continue
		}
		mark := ""
		if c["replace"] == true {
			mark = "  [replacement]"
		}
		p.line("  %s  %s%s", str(c, "operation"), str(c, "target"), mark)
		p.field("  Before", c["before"])
		p.field("  After", c["after"])
	}
}

var stateNames = map[string]string{
	"planned": "Local preview", "previewed": "Preview", "unchanged": "Unchanged", "configured": "Configured",
	"validated": "Validated · temporary edit discarded", "committed": "Committed to Google Play",
	"shared": "Internal sharing link created", "submitted": "Data safety submitted",
}

func (p *printer) operation(d object) {
	state := str(d, "state")
	p.line("%s  ·  %s", valueOr(stateNames[state], state), str(d, "packageName"))
	p.fields(d, "track", "versionCodes", "review", "trackAliases", "editId", "email", "developerId", "accessState", "permissions", "cloud", "rows", "answered", "sha256")
	if state == "planned" {
		p.localPlan(d)
	}
	if build := nested(d, "artifact"); build != nil {
		p.build(build)
	}
	p.fields(d, "downloadUrl", "certificateFingerprint")
	if _, ok := d["changes"]; ok {
		p.changes(d)
	}
	if len(items(d, "warnings")) > 0 {
		p.section("Review")
		p.lines(items(d, "warnings"))
	}
	if state == "previewed" || state == "planned" || state == "validated" {
		if required := items(d, "requires"); len(required) > 0 {
			p.section("Required to apply")
			p.lines(required)
		}
	}
	if d["planId"] != nil {
		p.line("")
		p.field("Plan ID", d["planId"])
		p.field("Diff ID", d["diffId"])
	}
	if state == "committed" {
		p.line("\nCheck review and availability with gpcli status.")
	}
	if next := str(d, "next"); next != "" {
		p.line("\n%s", next)
	}
}
