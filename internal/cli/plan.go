package cli

import "slices"

type imageSet struct {
	Language string         `json:"language"`
	Type     string         `json:"type"`
	Files    []plannedImage `json:"files"`
}

type releaseNote struct {
	Language string `json:"language"`
	Text     string `json:"text"`
}

type trackRelease struct {
	Status   string        `json:"status"`
	Name     string        `json:"name,omitempty"`
	Codes    codes         `json:"versionCodes"`
	Notes    []releaseNote `json:"releaseNotes,omitempty"`
	Fraction *float64      `json:"userFraction,omitempty"`
	Priority *int          `json:"inAppUpdatePriority,omitempty"`
	Target   *targeting    `json:"countryTargeting,omitempty"`
}

type releasePlan struct {
	Track    string       `json:"track"`
	Body     trackRelease `json:"body"`
	Artifact *artifact    `json:"artifact,omitempty"`
	Mapping  *FileInfo    `json:"mapping,omitempty"`
	Symbols  *FileInfo    `json:"nativeSymbols,omitempty"`
}

type desired struct {
	Package  string                       `json:"packageName"`
	Review   string                       `json:"review"`
	Details  map[string]string            `json:"details,omitempty"`
	Listings map[string]map[string]string `json:"listings"`
	Images   []imageSet                   `json:"images"`
	Testing  map[string]testSettings      `json:"testing"`
	Release  *releasePlan                 `json:"release,omitempty"`
}

type plan struct {
	desired
	ID       string   `json:"planId"`
	Warnings []string `json:"warnings"`
	Requires []string `json:"requires"`
}

func planRelease(root, pkg string, r *releaseInput, build *artifact) (*releasePlan, error) {
	rel := &releasePlan{Track: r.Track, Body: trackRelease{
		Status: r.Status, Name: r.Name, Codes: r.Versions, Fraction: r.Fraction, Priority: r.Priority, Target: r.Target,
	}}
	if r.Artifact != "" {
		if build == nil {
			a, err := inspectArtifact(root, r.Artifact, pkg, releaseBuild)
			if err != nil {
				return nil, err
			}
			build = &a
		}
		rel.Artifact = build
		rel.Body.Codes = append([]string{build.Code}, r.Retain...)
		if !unique(rel.Body.Codes) {
			return nil, invalid("release.retainVersionCodes", "Do not repeat the uploaded version.")
		}
	}
	for _, lang := range sorted(r.Notes) {
		s, err := r.Notes[lang].read(root, "releaseNotes", "release.releaseNotes."+lang)
		if err != nil {
			return nil, err
		}
		rel.Body.Notes = append(rel.Body.Notes, releaseNote{lang, s})
	}
	var err error
	if r.Mapping != "" {
		rel.Mapping, err = debugFile(root, r.Mapping, false)
		if err != nil {
			return nil, err
		}
	}
	if r.Symbols != "" {
		rel.Symbols, err = debugFile(root, r.Symbols, true)
		if err != nil {
			return nil, err
		}
	}
	return rel, nil
}

func planListing(root, lang string, l listingInput, p *plan) error {
	text := map[string]string{}
	sources := map[string]*textSource{"title": l.Title, "shortDescription": l.Short, "fullDescription": l.Full}
	for _, key := range sorted(sources) {
		if sources[key] == nil {
			continue
		}
		s, err := sources[key].read(root, key, "listings."+lang+"."+key)
		if err != nil {
			return err
		}
		text[key] = s
	}
	if l.Video != "" {
		text["video"] = l.Video
	}
	if len(text) > 0 {
		p.Listings[lang] = text
	}
	for _, kind := range imageTypes {
		sources, ok := l.Images[kind]
		if !ok {
			continue
		}
		set := imageSet{Language: lang, Type: kind}
		for _, src := range sources {
			img, _, err := imageBytes(root, kind, src)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(set.Files, func(other plannedImage) bool { return other.SHA == img.SHA }) {
				return invalid(img.File, "Duplicate image within one screenshot set.")
			}
			set.Files = append(set.Files, img)
		}
		if kind == "phoneScreenshots" && len(set.Files) < 2 {
			p.Warnings = append(p.Warnings, lang+" has fewer than two phone screenshots. Uploading replaces this entire set.")
		}
		p.Images = append(p.Images, set)
	}
	return nil
}

func makePlan(root string, m manifest, build *artifact) (plan, error) {
	p := plan{desired: desired{Package: m.Package, Review: m.Review, Details: m.Details, Listings: map[string]map[string]string{}, Images: []imageSet{}, Testing: m.Testing}, Requires: []string{"--confirm " + m.Package}, Warnings: []string{}}
	if len(m.Listings) > 0 || len(m.Details) > 0 {
		p.Warnings = append(p.Warnings, "Store metadata and images affect all tracks, even for test or draft releases.")
	}
	if m.Review == "defer" {
		p.Warnings = append(p.Warnings, "Deferred changes may require manual submission from Play Console.")
	}
	for _, lang := range sorted(m.Listings) {
		if err := planListing(root, lang, m.Listings[lang], &p); err != nil {
			return p, err
		}
	}
	if slices.ContainsFunc(p.Images, func(set imageSet) bool {
		return slices.ContainsFunc(set.Files, func(file plannedImage) bool { return file.Prepare })
	}) {
		p.Warnings = append(p.Warnings, "Review the converted images before publishing. Fixed-size graphics are center-cropped. Screenshots keep their aspect ratio.")
	}
	var err error
	if m.Release != nil {
		if production(m.Release.Track) {
			p.Requires = append(p.Requires, "--allow-production")
		}
		p.Release, err = planRelease(root, m.Package, m.Release, build)
		if err != nil {
			return p, err
		}
		if p.Release.Artifact != nil {
			p.Warnings = append(p.Warnings, "Signing metadata was detected. Google Play verifies signature validity and key ownership.")
		}
	}
	p.ID, err = digest(p.desired)
	return p, err
}
