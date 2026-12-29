package cli

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type textSource struct {
	Literal string
	File    string `json:"file"`
}

func (t *textSource) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &t.Literal)
	}
	type source textSource
	return json.Unmarshal(b, (*source)(t))
}

var limits = map[string]int{"title": 30, "shortDescription": 80, "fullDescription": 4000, "releaseNotes": 500}
var credentialsPattern = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----|"(?:private_key|refresh_token|client_secret)"\s*:`)

func checked(s, key, path string) (string, error) {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	if n := utf8.RuneCountInString(s); strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) || n > limits[key] {
		return "", invalid(path, fmt.Sprintf("%s must have 1–%d characters (got %d).", key, limits[key], n))
	}
	if (key == "title" || key == "shortDescription") && !singleLine(s) {
		return "", invalid(path, "Expected a single line.")
	}
	if credentialsPattern.MatchString(s) {
		return "", invalid(path, "Possible credential material found in store copy.")
	}
	return s, nil
}

func (t textSource) read(root, key, path string) (string, error) {
	s := t.Literal
	if t.File != "" {
		if !singleLine(t.File) {
			return "", invalid(path, "Invalid text file path.")
		}
		p := resolve(root, t.File)
		data, err := readFile(p, 128*1024)
		if err != nil {
			return "", err
		}
		text, err := decodeText(data, p)
		if err != nil {
			return "", err
		}
		s = strings.TrimRightFunc(text, unicode.IsSpace)
	}
	return checked(s, key, path)
}

type brief struct {
	Title    string   `json:"title"`
	Summary  string   `json:"summary"`
	Intro    string   `json:"intro"`
	Features []any    `json:"features"`
	Closing  string   `json:"closing"`
	Changes  []string `json:"changes"`
	Video    string   `json:"video"`
}

type copyResult struct {
	Listings map[string]map[string]string `json:"listings"`
	Notes    map[string]string            `json:"releaseNotes"`
}

func (a *App) compose(path string) (copyResult, error) {
	out := copyResult{map[string]map[string]string{}, map[string]string{}}
	input, err := a.readJSON(path)
	if err != nil {
		return out, err
	}
	if err = a.validateSchema("brief", input); err != nil {
		return out, err
	}
	var byLang map[string]brief
	if err = convert(input, &byLang); err != nil {
		return out, invalid(path, "Invalid brief.")
	}
	for _, lang := range sorted(byLang) {
		b := byLang[lang]
		if !validLanguage(lang) {
			return out, invalid(lang, "Invalid language code.")
		}
		var features []string
		for _, f := range b.Features {
			var line string
			switch v := f.(type) {
			case string:
				line = v
			case object:
				line = fmt.Sprint(v["name"], " — ", v["benefit"])
			}
			if !singleLine(line) {
				return out, invalid(lang+".features", "Use a single line per feature.")
			}
			features = append(features, "• "+line)
		}
		parts := []string{valueOr(b.Intro, b.Summary), strings.Join(features, "\n")}
		if b.Closing != "" {
			parts = append(parts, b.Closing)
		}
		listing := map[string]string{"title": b.Title, "shortDescription": b.Summary, "fullDescription": strings.Join(parts, "\n\n")}
		for _, k := range sorted(listing) {
			listing[k], err = checked(listing[k], k, lang+"."+k)
			if err != nil {
				return out, err
			}
		}
		if b.Video != "" {
			if !validURL(b.Video, true) {
				return out, invalid(lang+".video", "Use a YouTube URL without credentials.")
			}
			listing["video"] = b.Video
		}
		out.Listings[lang] = listing
		if len(b.Changes) > 0 {
			for i, s := range b.Changes {
				if !singleLine(s) {
					return out, invalid(lang+".changes", "Use one line per release note.")
				}
				b.Changes[i] = "• " + s
			}
			out.Notes[lang], err = checked(strings.Join(b.Changes, "\n"), "releaseNotes", lang+".changes")
			if err != nil {
				return out, err
			}
		}
	}
	return out, nil
}
