package cli

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
)

func versionString(m object) string {
	switch code := m["versionCode"].(type) {
	case string:
		return code
	case float64:
		return strconv.FormatFloat(code, 'f', -1, 64)
	}
	return ""
}

func checkBinary(remote object, local *artifact) error {
	if versionString(remote) != local.Code {
		return failure(exitAPI, "VERSION_MISMATCH", "Google Play returned a different version code from the build manifest.", "")
	}
	binary, _ := remote["binary"].(object)
	sha := hashHex(valueOr(str(remote, "sha256"), str(binary, "sha256")))
	if sha == "" || sha != local.SHA {
		return conflict("VERSION_CONFLICT", "Version "+local.Code+" does not match the selected file on Google Play.", "Use a new version code for a different binary. Supply versionCodes to promote an existing build.")
	}
	return nil
}

func (s *staging) uploadActions(rel *releasePlan) error {
	build := rel.Artifact
	if build == nil {
		return nil
	}
	resource := "bundles"
	if build.Kind == "apk" {
		resource = "apks"
	}
	existing, err := s.list(resource, resource)
	if err != nil {
		return err
	}
	for _, v := range existing {
		if versionString(v) != build.Code {
			continue
		}
		if err := checkBinary(v, build); err != nil {
			return err
		}
		if rel.Mapping != nil || rel.Symbols != nil {
			s.warnings = append(s.warnings, "Existing build reused. Debug files are only attached during a new binary upload.")
		}
		return nil
	}
	s.add(object{"operation": resource + ".upload", "target": build.Code, "after": build}, func() error {
		result, err := s.client.uploadFile(s.path+"/"+resource, s.root, build.FileInfo)
		if err != nil {
			return err
		}
		return checkBinary(result, build)
	})
	for _, debug := range []struct {
		kind string
		file *FileInfo
	}{{"proguard", rel.Mapping}, {"nativeCode", rel.Symbols}} {
		if debug.file == nil {
			continue
		}
		target := "apks/" + build.Code + "/deobfuscationFiles/" + debug.kind
		s.add(object{"operation": "deobfuscationfiles.upload", "target": target, "after": debug.file}, func() error {
			result, err := s.client.uploadFile(s.path+"/"+target, s.root, *debug.file)
			if err != nil {
				return err
			}
			f, _ := result["deobfuscationFile"].(object)
			if str(f, "symbolType") != debug.kind {
				return unexpected("Missing or inconsistent debug file type from Google Play.")
			}
			return nil
		})
	}
	return nil
}

func mergeRelease(old *trackRelease, r trackRelease) trackRelease {
	if old != nil {
		if r.Name == "" {
			r.Name = old.Name
		}
		if r.Fraction == nil {
			r.Fraction = old.Fraction
		}
		if r.Priority == nil {
			r.Priority = old.Priority
		}
		if r.Target == nil {
			r.Target = old.Target
		}
		notes := slices.Clone(old.Notes)
		positions := map[string]int{}
		for i, n := range notes {
			positions[n.Language] = i
		}
		for _, n := range r.Notes {
			if i, ok := positions[n.Language]; ok {
				notes[i] = n
			} else {
				notes = append(notes, n)
			}
		}
		r.Notes = notes
	}
	if r.Status != "inProgress" && r.Status != "halted" {
		r.Fraction = nil
	}
	if r.Status != "inProgress" {
		r.Target = nil
	}
	return r
}

func ordered(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

func comparableRelease(r trackRelease) trackRelease {
	r.Codes = ordered(r.Codes)
	if r.Priority == nil {
		r.Priority = new(int)
	}
	r.Notes = append([]releaseNote{}, r.Notes...)
	slices.SortFunc(r.Notes, func(a, b releaseNote) int { return strings.Compare(a.Language, b.Language) })
	if r.Target != nil {
		country := *r.Target
		country.Countries = ordered(country.Countries)
		if country.Rest == nil {
			country.Rest = new(bool)
		}
		r.Target = &country
	}
	return r
}

func (s *staging) releaseActions(rel *releasePlan) error {
	target := "tracks/" + segment(rel.Track)
	before := []object{}
	if !s.creating[rel.Track] {
		current, err := s.get(target)
		if err != nil {
			return err
		}
		if track := str(current, "track"); track != "" && track != rel.Track {
			return unexpected("Google returned a different track ID.")
		}
		before, err = records(current, "releases")
		if err != nil {
			return err
		}
	}
	var existing []trackRelease
	if convert(before, &existing) != nil {
		return unexpected("Invalid releases in the Play track.")
	}
	var active *trackRelease
	replace := false
	wanted := ordered(rel.Body.Codes)
	for i := range existing {
		r := &existing[i]
		if slices.Equal(ordered(r.Codes), wanted) {
			if active != nil {
				return unexpected("Multiple releases have the requested version codes.")
			}
			active = r
			continue
		}
		if r.Status != "completed" || len(r.Codes) > 1 && slices.ContainsFunc(r.Codes, func(v string) bool { return !slices.Contains(wanted, v) }) {
			replace = true
		}
	}
	if rel.Body.Status == "halted" && (active == nil || active.Status == "draft") {
		return conflict("NO_ACTIVE_RELEASE", "Only an active version on this track can be halted.", "Inspect the track and specify the complete set of active versionCodes.")
	}
	after := mergeRelease(active, rel.Body)
	if err := s.uploadActions(rel); err != nil {
		return err
	}
	if active != nil && reflect.DeepEqual(comparableRelease(*active), comparableRelease(after)) {
		return nil
	}
	change := object{"operation": "tracks.update", "target": target, "before": before, "after": after, "replace": replace}
	s.queue(change, "PUT", target, object{"track": rel.Track, "releases": []trackRelease{after}})
	return nil
}
