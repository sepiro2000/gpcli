package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// Only init discovers builds. Direct publishing must never attach an artifact
// merely because the current directory happens to be an Android project.
func discoverBuild() (string, error) {
	match := regexp.MustCompile(`(?i)release.*\.(?:aab|apk)$`)
	skip := regexp.MustCompile(`(?i)debug|unsigned|androidTest`)
	var bundles, apks []string
	for _, dir := range []string{"app/build/outputs", "android/app/build/outputs", "build/app/outputs"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() || !match.MatchString(path) || skip.MatchString(path) {
				return nil
			}
			if strings.EqualFold(filepath.Ext(path), ".aab") {
				bundles = append(bundles, path)
			} else {
				apks = append(apks, path)
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if len(bundles) == 0 {
		bundles = apks
	}
	switch len(bundles) {
	case 0:
		return "", nil
	case 1:
		return bundles[0], nil
	default:
		return "", conflict("AMBIGUOUS_BUILD", "Multiple release artifacts found.", "Specify the intended file with --artifact.").with("candidates", bundles)
	}
}

func visibleEntries(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(entries, func(d os.DirEntry) bool { return strings.HasPrefix(d.Name(), ".") }), nil
}

func assetSource(root, path string, prepare bool) (any, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && !(prepare && ext == ".webp") {
		return nil, invalid(path, "Use PNG or JPEG files. Enable --prepare-images for WebP input.")
	}
	file := relative(root, path)
	if prepare {
		return imageSource{File: file, Prepare: true}, nil
	}
	return file, nil
}

func scanImages(root, dir string, prepare bool) (object, error) {
	entries, err := visibleEntries(dir)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, invalid(dir, "Missing store images.")
	}
	images := object{}
	order := collate.New(language.English, collate.Numeric)
	for _, d := range entries {
		path := filepath.Join(dir, d.Name())
		key := d.Name()
		if d.Type().IsRegular() {
			key = strings.TrimSuffix(key, filepath.Ext(key))
		}
		if !slices.Contains(imageTypes, key) || images[key] != nil {
			return nil, invalid(path, "Unknown or duplicate image type. Use icon.png, featureGraphic.png or a screenshot directory.")
		}
		if !screenshot(key) {
			if !d.Type().IsRegular() {
				return nil, invalid(path, "Expected a single image file.")
			}
			images[key], err = assetSource(root, path, prepare)
			if err != nil {
				return nil, err
			}
			continue
		}
		if !d.IsDir() {
			return nil, invalid(path, "Expected a directory of numbered screenshots.")
		}
		shots, err := visibleEntries(path)
		if err != nil {
			return nil, err
		}
		if len(shots) == 0 {
			return nil, invalid(path, "A screenshot directory cannot be empty.")
		}
		slices.SortStableFunc(shots, func(a, b os.DirEntry) int { return order.CompareString(a.Name(), b.Name()) })
		var sources []any
		for _, file := range shots {
			f := filepath.Join(path, file.Name())
			if !file.Type().IsRegular() {
				return nil, invalid(f, "Expected a regular screenshot file.")
			}
			source, err := assetSource(root, f, prepare)
			if err != nil {
				return nil, err
			}
			sources = append(sources, source)
		}
		images[key] = sources
	}
	return images, nil
}

func addAssets(listings map[string]object, root, folder string, prepare bool) error {
	locales, err := visibleEntries(folder)
	if err != nil {
		return err
	}
	if len(locales) == 0 {
		return invalid(folder, "No asset language directories found.")
	}
	for _, d := range locales {
		lang := d.Name()
		dir := filepath.Join(folder, lang)
		if !d.IsDir() || !validLanguage(lang) {
			return invalid(dir, "Expected a directory per locale, e.g. ko-KR.")
		}
		images, err := scanImages(root, dir, prepare)
		if err != nil {
			return err
		}
		if listings[lang] == nil {
			listings[lang] = object{}
		}
		listings[lang]["images"] = images
	}
	return nil
}

type inputSource struct {
	raw      object
	manifest manifest
	build    *artifact
	template bool
}

func (a *App) fromFlags(o args, root string) (inputSource, error) {
	var src inputSource
	f := o.flags
	initMode := o.command == "init"
	file, pkg := f["artifact"], f["package"]
	var err error
	if initMode && !o.any("metadata-only", "version-code", "artifact") {
		file, err = discoverBuild()
		if err != nil {
			return src, err
		}
	}
	if file != "" {
		file = relative(root, file)
		info, err := inspectArtifact(root, file, pkg, releaseBuild)
		if err != nil {
			return src, err
		}
		pkg = info.Package
		src.build = &info
	}
	if pkg == "" {
		return src, o.usage("Supply --package or a signed --artifact.")
	}
	raw := object{"packageName": pkg, "schemaVersion": 1}
	if o.has("review") {
		raw["review"] = f["review"]
	}
	listings := map[string]object{}
	var notes map[string]string
	if err := addLocaleFlags(o, root, listings); err != nil {
		return src, err
	}
	if o.has("release-notes") {
		notes = map[string]string{f["language"]: f["release-notes"]}
	}
	if o.has("brief") {
		result, err := a.compose(f["brief"])
		if err != nil {
			return src, err
		}
		notes = result.Notes
		for lang, listing := range result.Listings {
			if listings[lang] == nil {
				listings[lang] = object{}
			}
			for k, v := range listing {
				listings[lang][k] = v
			}
		}
	}
	if o.has("assets") {
		if err := addAssets(listings, root, f["assets"], o.has("prepare-images")); err != nil {
			return src, err
		}
	}
	if len(listings) > 0 {
		raw["listings"] = listings
	}
	details := object{}
	if o.has("default-language") {
		details["defaultLanguage"] = f["default-language"]
	}
	if o.has("contact-email") {
		details["contactEmail"] = f["contact-email"]
	}
	if len(details) > 0 {
		raw["details"] = details
	}
	metadata := len(details)+len(listings) > 0
	if o.has("metadata-only") && !metadata {
		return src, o.usage("Supply store text, images or contact details.")
	}
	if file != "" || o.any("version-code", "track", "status", "user-fraction") || !metadata {
		release := object{"track": valueOr(f["track"], "internal"), "status": valueOr(f["status"], "draft")}
		switch {
		case o.has("version-code"):
			release["versionCodes"] = []string{f["version-code"]}
		case file != "":
			release["artifact"] = file
		case initMode:
			src.template = true
			release["artifact"] = "app-release.aab"
		default:
			return src, o.usage("Provide --artifact or --version-code for a release, or supply store metadata.")
		}
		if o.has("user-fraction") {
			num, err := strconv.ParseFloat(f["user-fraction"], 64)
			if err != nil || !(num > 0 && num < 1) {
				return src, invalid("user-fraction", "Use a fraction strictly between 0 and 1.")
			}
			release["userFraction"] = num
		}
		if len(notes) > 0 {
			release["releaseNotes"] = notes
		}
		raw["release"] = release
	} else if len(notes) > 0 {
		return src, invalid("releaseNotes", "Release notes require --artifact or --version-code. Omit changes in a metadata-only brief.")
	}
	src.raw = raw
	src.manifest, err = a.parseManifest(raw)
	return src, err
}

func (a *App) initManifest(o args) (object, error) {
	file := o.file()
	if file != "-" {
		if err := checkNewFile(file); err != nil {
			return nil, err
		}
	}
	src, err := a.fromFlags(o, rootDir(file))
	if err != nil {
		return nil, err
	}
	warnings := []string{}
	if src.template {
		warnings = append(warnings, "Template only. Set release.artifact to a signed build before running plan.")
	}
	result := object{"file": nil, "manifest": src.raw, "warnings": warnings}
	if file != "-" {
		if err := newJSON(file, src.raw); err != nil {
			return nil, err
		}
		result["file"] = file
	}
	return result, nil
}

func (a *App) loadPlan(o args) (plan, string, error) {
	root := rootDir(o.file())
	var source inputSource
	var err error
	if o.direct() {
		source, err = a.fromFlags(o, root)
	} else {
		source.manifest, err = a.loadManifest(o.file())
	}
	if err != nil {
		return plan{}, root, err
	}
	p, err := makePlan(root, source.manifest, source.build)
	if err == nil {
		err = pin(p.ID, o.flags["expect"], "planId")
	}
	return p, root, err
}

// A single language can be supplied directly for small edits. A directory
// scan uses numeric filename order. Explicit files always keep argument order.
func addLocaleFlags(o args, root string, listings map[string]object) error {
	if !o.has("language") {
		return nil
	}
	lang := o.flags["language"]
	if !validLanguage(lang) {
		return o.usage("Provide --language with a locale such as ko-KR.")
	}
	listing := object{}
	for flag, key := range map[string]string{"title": "title", "short-description": "shortDescription", "full-description": "fullDescription", "video": "video"} {
		if o.has(flag) {
			listing[key] = o.flags[flag]
		}
	}
	if o.has("file") {
		kind := o.flags["type"]
		if !slices.Contains(imageTypes, kind) {
			return invalid("type", "Unknown Play image type.").with("allowed", imageTypes)
		}
		if len(o.files) > 1 && !screenshot(kind) {
			return o.usage("Only screenshot sets accept multiple files.")
		}
		var sources []any
		for _, file := range o.files {
			name := relative(root, file)
			var source any = name
			if o.has("prepare-images") {
				source = imageSource{File: name, Prepare: true}
			}
			sources = append(sources, source)
		}
		var group any = sources
		if !screenshot(kind) {
			group = sources[0]
		}
		listing["images"] = object{kind: group}
	}
	if len(listing) > 0 {
		listings[lang] = listing
	}
	return nil
}
