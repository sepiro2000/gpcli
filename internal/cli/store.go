package cli

import (
	"encoding/base64"
	"encoding/hex"
	"maps"
	"net/url"
	"slices"
	"strings"
)

func aiState(f plannedImage) string {
	if f.AI == nil {
		return ""
	}
	if *f.AI {
		return "aiGeneratedStateAiGeneratedDeveloperAttested"
	}
	return "aiGeneratedStateNotAiGenerated"
}

func hashHex(s string) string {
	if len(s) == 64 {
		if _, err := hex.DecodeString(s); err == nil {
			return strings.ToLower(s)
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if data, err := enc.DecodeString(s); err == nil && len(data) == 32 {
			return hex.EncodeToString(data)
		}
	}
	return ""
}

type imageIdentity struct {
	SHA string `json:"sha256,omitempty"`
	AI  string `json:"aiGeneratedState,omitempty"`
}

func (s *staging) imageActions(set imageSet, isNew bool) error {
	resource := "listings/" + segment(set.Language) + "/" + set.Type
	var existing []object
	var err error
	if !isNew {
		existing, err = s.list(resource, "images")
		if err != nil {
			return err
		}
	}
	before := make([]imageIdentity, len(existing))
	after := make([]imageIdentity, len(set.Files))
	for i, img := range set.Files {
		after[i] = imageIdentity{img.SHA, aiState(img)}
	}
	prefix := len(existing) <= len(after)
	for i, remote := range existing {
		old := imageIdentity{hashHex(str(remote, "sha256")), str(remote, "aiGeneratedState")}
		before[i] = old
		if prefix && (old.SHA != after[i].SHA || after[i].AI != "" && old.AI != after[i].AI) {
			prefix = false
		}
	}
	if prefix && len(existing) == len(after) {
		return nil
	}
	files := set.Files
	operation := "images.replace"
	if prefix {
		files = files[len(existing):]
		operation = "images.append"
	}
	change := object{"operation": operation, "target": resource, "before": before, "after": after, "replace": !prefix}
	s.add(change, func() error {
		if !prefix {
			if err := s.write("DELETE", resource, nil); err != nil {
				return err
			}
		}
		for _, f := range files {
			info, data, err := imageBytes(s.root, set.Type, imageSource{f.File, f.Prepare, f.AI})
			if err != nil {
				return err
			}
			if err = verifyHash(info.SHA, f.SHA, f.File); err != nil {
				return err
			}
			params := url.Values{}
			if state := aiState(f); state != "" {
				params.Set("aiGeneratedState", state)
			}
			result, err := s.client.uploadBytes(s.path+"/"+resource, f.MIME, data, params)
			if err != nil {
				return err
			}
			uploaded, ok := result["image"].(object)
			if !ok {
				return unexpected("Missing uploaded image.")
			}
			if _, present := uploaded["sha256"]; present {
				sha := hashHex(str(uploaded, "sha256"))
				if sha == "" {
					return unexpected("Invalid SHA-256 for uploaded image.")
				}
				if err = verifyHash(sha, f.SHA, f.File); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return nil
}

func delta(current object, wanted map[string]string) (object, object) {
	before, after := object{}, object{}
	for key, value := range wanted {
		if current[key] != value {
			before[key] = current[key]
			after[key] = value
		}
	}
	return before, after
}

func (s *staging) storeActions(p plan) error {
	languages := map[string]bool{}
	for lang := range p.Listings {
		languages[lang] = true
	}
	for _, set := range p.Images {
		languages[set.Language] = true
	}
	if len(languages) > 0 {
		rows, err := s.list("listings", "listings")
		if err != nil {
			return err
		}
		remote := map[string]object{}
		for _, row := range rows {
			lang := str(row, "language")
			if !validResource(lang) || remote[lang] != nil {
				return unexpected("Invalid or duplicate language in store listings.")
			}
			remote[lang] = row
		}
		for _, lang := range sorted(languages) {
			original, wanted := remote[lang], p.Listings[lang]
			op, method := "listings.patch", "PATCH"
			if original == nil {
				if wanted["title"] == "" || wanted["shortDescription"] == "" || wanted["fullDescription"] == "" {
					return conflict("INCOMPLETE_LISTING", "A new "+lang+" listing needs title, shortDescription and fullDescription.", "Supply the complete copy or select an existing language.")
				}
				op, method = "listings.create", "PUT"
			}
			target := "listings/" + segment(lang)
			before, after := delta(original, wanted)
			if len(after) == 0 {
				continue
			}
			body := maps.Clone(after)
			body["language"] = lang
			s.queue(object{"operation": op, "target": target, "before": before, "after": after}, method, target, body)
		}
		for _, set := range p.Images {
			if err := s.imageActions(set, remote[set.Language] == nil); err != nil {
				return err
			}
		}
	}
	if len(p.Details) > 0 {
		current, err := s.get("details")
		if err != nil {
			return err
		}
		before, after := delta(current, p.Details)
		if len(after) > 0 {
			s.queue(object{"operation": "details.patch", "target": "details", "before": before, "after": after}, "PATCH", "details", after)
		}
	}
	return nil
}

func sortedGroups(groups []string) []string {
	out := make([]string, len(groups))
	for i, item := range groups {
		out[i] = strings.ToLower(item)
	}
	slices.Sort(out)
	return out
}

func (s *staging) testingActions(settings map[string]testSettings) error {
	for _, track := range sorted(settings) {
		config := settings[track]
		if config.Create {
			if _, err := s.get("tracks/" + segment(track)); err != nil {
				if asFailure(err).Code != "NOT_FOUND" {
					return err
				}
				form := "DEFAULT"
				if strings.HasPrefix(track, "wear:") {
					form = "WEAR"
				}
				if strings.HasPrefix(track, "automotive:") {
					form = "AUTOMOTIVE"
				}
				body := object{"track": track, "type": "CLOSED_TESTING", "formFactor": form}
				s.creating[track] = true
				s.queue(object{"operation": "tracks.create", "target": track, "after": body}, "POST", "tracks", body)
			}
		}
		if config.Groups == nil {
			continue
		}
		target := "testers/" + segment(track)
		var existing []string
		if !s.creating[track] {
			current, err := s.get(target)
			if err != nil {
				return err
			}
			existing, err = stringList(current, "googleGroups")
			if err != nil {
				return err
			}
		}
		before, after := sortedGroups(existing), sortedGroups(config.Groups)
		if slices.Equal(before, after) {
			continue
		}
		remove := slices.ContainsFunc(before, func(group string) bool { return !slices.Contains(after, group) })
		change := object{"operation": "testers.update", "target": target, "before": before, "after": after, "replace": remove}
		s.queue(change, "PUT", target, object{"googleGroups": after})
	}
	return nil
}
