package cli

import (
	"context"
	"runtime"
	"slices"
)

func (a *App) console(ctx context.Context, o args) (any, error) {
	c := a.client(ctx, false)
	switch o.command {
	case "share":
		return c.share(o)
	case "data-safety":
		return a.dataSafety(c, o)
	case "setup":
		m, err := a.loadManifest(o.file())
		if err != nil {
			return nil, err
		}
		return a.setup(ctx, o, m)
	case "status", "inspect", "doctor":
		pkg, track := o.flags["package"], o.flags["track"]
		if pkg == "" && (o.command != "doctor" || o.has("manifest")) {
			m, err := a.loadManifest(o.file())
			if err != nil {
				return nil, err
			}
			pkg = m.Package
			if m.Release != nil {
				track = valueOr(track, m.Release.Track)
			}
		}
		track = valueOr(track, "production")
		switch o.command {
		case "doctor":
			return c.doctor(pkg, track, o.has("online"))
		case "status":
			return c.status(pkg, track, o.flags["version-code"])
		default:
			return a.inspect(c, pkg, o)
		}
	}
	return nil, o.usage("Unknown command.")
}

func (c *client) status(pkg, track, version string) (object, error) {
	get := func(id string) (object, error) {
		return c.get(appPath(pkg) + "/tracks/" + segment(id) + "/releases")
	}
	actual := track
	data, err := get(track)
	if other := alternateTrack(track); err != nil && asFailure(err).Code == "NOT_FOUND" && other != "" {
		actual = other
		data, err = get(other)
	}
	if err != nil {
		return nil, err
	}
	releases, err := records(data, "releases")
	if err != nil {
		return nil, err
	}
	result := object{"packageName": pkg, "track": actual, "releases": releases}
	if actual != track {
		result["requestedTrack"] = track
	}
	if version != "" {
		filtered := []object{}
		for _, row := range releases {
			artifacts, err := records(row, "activeArtifacts")
			if err != nil {
				return nil, err
			}
			if slices.ContainsFunc(artifacts, func(item object) bool { return versionString(item) == version }) {
				filtered = append(filtered, row)
			}
		}
		result["versionCode"], result["found"], result["releases"] = version, len(filtered) > 0, filtered
	}
	return result, nil
}

// Remote content can never introduce a local file reference or a release
// instruction in an exported manifest. Only known literal fields are copied.
func literalFields(data object, keys ...string) (object, error) {
	selected := object{}
	for _, key := range keys {
		if v := data[key]; v != nil && v != "" {
			s, ok := v.(string)
			if !ok {
				return nil, invalid(key, "Expected a literal Play text field.")
			}
			selected[key] = s
		}
	}
	return selected, nil
}

func (a *App) saveMetadata(out, pkg string, details object, rows []object) (object, error) {
	contact, err := literalFields(details, "contactEmail", "contactPhone", "contactWebsite", "defaultLanguage")
	if err != nil {
		return nil, err
	}
	listings := object{}
	seen := map[string]bool{}
	for _, row := range rows {
		lang := str(row, "language")
		if !validLanguage(lang) || seen[lang] {
			return nil, invalid("language", "Invalid or duplicate language returned by Play.")
		}
		seen[lang] = true
		text, err := literalFields(row, "title", "shortDescription", "fullDescription", "video")
		if err != nil {
			return nil, err
		}
		if len(text) > 0 {
			listings[lang] = text
		}
	}
	raw := object{"schemaVersion": 1, "packageName": pkg}
	if len(contact) > 0 {
		raw["details"] = contact
	}
	if len(listings) > 0 {
		raw["listings"] = listings
	}
	m, err := a.parseManifest(raw)
	if err != nil {
		return nil, err
	}
	p, err := makePlan(".", m, nil)
	if err != nil {
		return nil, err
	}
	exported := object{"manifest": raw, "file": nil, "planId": p.ID}
	if out != "-" {
		if err := newJSON(out, raw); err != nil {
			return nil, err
		}
		exported["file"] = out
	}
	return exported, nil
}

func (a *App) inspect(c *client, pkg string, o args) (object, error) {
	out := o.flags["out"]
	if out != "" && out != "-" {
		if err := checkNewFile(out); err != nil {
			return nil, err
		}
	}
	state, err := c.withEdit(pkg, func(e *edit) (object, error) {
		details, err := e.get("details")
		if err != nil {
			return nil, err
		}
		listings, err := e.list("listings", "listings")
		if err != nil {
			return nil, err
		}
		tracks, err := e.list("tracks", "tracks")
		if err != nil {
			return nil, err
		}
		state := object{"packageName": pkg, "details": details, "listings": listings, "tracks": tracks}
		if o.has("images") {
			images := []object{}
			for _, l := range listings {
				lang := str(l, "language")
				if !validResource(lang) {
					return nil, unexpected("Missing or invalid listing language.")
				}
				for _, kind := range imageTypes {
					set, err := e.list("listings/"+segment(lang)+"/"+kind, "images")
					if err != nil {
						return nil, err
					}
					if len(set) > 0 {
						images = append(images, object{"language": lang, "type": kind, "images": set})
					}
				}
			}
			state["images"] = images
		}
		if o.has("artifacts") {
			for _, key := range []string{"bundles", "apks"} {
				state[key], err = e.list(key, key)
				if err != nil {
					return nil, err
				}
			}
		}
		for _, key := range []string{"testers", "countries"} {
			if !o.has(key) {
				continue
			}
			resource := "testers"
			if key == "countries" {
				resource = "countryAvailability"
			}
			id := selectTrack(o.flags[key], tracks)
			data, err := e.get(resource + "/" + segment(id))
			if err != nil {
				return nil, err
			}
			data["track"] = id
			state[resource] = data
		}
		return state, nil
	})
	if err != nil {
		return nil, err
	}
	if out != "" {
		state["metadata"], err = a.saveMetadata(out, pkg, state["details"].(object), state["listings"].([]object))
		if err != nil {
			return nil, err
		}
	}
	return state, nil
}

var manualChecks = []object{
	{"id": "access", "task": "Enable the Google Play Android Developer API and grant only necessary app permissions.", "url": "https://developers.google.com/android-publisher/getting_started"},
	{"id": "app", "task": "Create the app in Play Console. Confirm developer verification, declarations, app signing and the first signed upload.", "url": "https://support.google.com/googleplay/android-developer/answer/9859152"},
	{"id": "content", "task": "Check the privacy policy, Data safety, app access, ads, audience, content rating and required permission declarations.", "url": "https://support.google.com/googleplay/android-developer/answer/9859455"},
	{"id": "distribution", "task": "Check category, pricing, countries, managed publishing and any pending review in Play Console.", "url": "https://support.google.com/googleplay/android-developer/answer/9859348"},
	{"id": "testing", "task": "If required for this developer account, run closed testing and obtain production access.", "url": "https://support.google.com/googleplay/android-developer/answer/14151465"},
	{"id": "assets", "task": "Check the default store listing, support address, screenshots, app icon and feature graphic.", "url": "https://support.google.com/googleplay/android-developer/answer/9866151"},
}

func (c *client) doctor(pkg, track string, online bool) (object, error) {
	verified := "not-checked"
	if online {
		if pkg != "" {
			status, err := c.status(pkg, track, "")
			if err != nil {
				return nil, err
			}
			track = str(status, "track")
			verified = "releases.list"
		} else {
			if _, err := c.credentials(); err != nil {
				return nil, err
			}
			verified = "token-available"
		}
	}
	result := object{"version": Version, "go": runtime.Version(), "platform": runtime.GOOS + "/" + runtime.GOARCH,
		"auth":  object{"source": credentialSource(), "scope": playScope, "verified": verified},
		"track": track, "manualChecks": manualChecks,
		"note": "Confirm the checklist in Play Console. Only an actual edit tests write permissions."}
	if pkg != "" {
		result["packageName"] = pkg
	}
	return result, nil
}
