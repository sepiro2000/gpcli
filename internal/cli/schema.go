package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
)

var (
	packageID     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z][A-Za-z0-9_]*)+$`)
	trackID       = regexp.MustCompile(`^[\pL\pN][\pL\pN_.:-]*(?: [\pL\pN_.:-]+)*$`)
	localeID      = regexp.MustCompile(`^[a-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$`)
	codeID        = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
	reservedTrack = regexp.MustCompile(`(?i)(^|:)(qa|internal|alpha|beta|production)$`)
	newFormFactor = regexp.MustCompile(`^(wear|automotive):[^:]+$`)
)

func validPackage(s string) bool { return len(s) <= 255 && packageID.MatchString(s) }
func validTrack(s string) bool   { return utf8.RuneCountInString(s) <= 128 && trackID.MatchString(s) }
func validLanguage(s string) bool {
	if !localeID.MatchString(s) {
		return false
	}
	_, e := language.Parse(s)
	return e == nil
}

func production(track string) bool {
	track = strings.ToLower(track)
	return track == "production" || strings.HasSuffix(track, ":production")
}

func validVersion(s string) bool {
	n, e := strconv.ParseInt(s, 10, 64)
	return e == nil && codeID.MatchString(s) && n <= 2100000000
}

func singleLine(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\x00\n\r")
}

func validURL(s string, video bool) bool {
	u, err := url.Parse(s)
	if err != nil || !singleLine(s) || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	if !video {
		return true
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(strings.TrimPrefix(host, "www."), "m.")
	return host == "youtube.com" || host == "youtu.be"
}

func unique(items []string) bool {
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func (a *App) schema(name string) (any, error) {
	buf, err := fs.ReadFile(a.Files, "schemas/"+name+".schema.json")
	if err != nil {
		return nil, err
	}
	var doc any
	err = json.Unmarshal(buf, &doc)
	return doc, err
}

func (a *App) validateSchema(name string, data any) error {
	if a.schemas == nil {
		a.schemas = map[string]*jsonschema.Schema{}
	}
	s := a.schemas[name]
	if s == nil {
		doc, err := a.schema(name)
		if err != nil {
			return err
		}
		c := jsonschema.NewCompiler()
		c.AssertFormat()
		// JSON Schema uses ECMAScript escape sequences. Only the two ASCII
		// boundaries below require translation for the Go regexp engine.
		c.UseRegexpEngine(func(pattern string) (jsonschema.Regexp, error) {
			return regexp.Compile(strings.NewReplacer(`\u0000`, `\x00`, `\u007f`, `\x7f`).Replace(pattern))
		})
		loc := "https://gpcli.invalid/" + name + ".schema.json"
		if err = c.AddResource(loc, doc); err != nil {
			return err
		}
		s, err = c.Compile(loc)
		if err != nil {
			return err
		}
		a.schemas[name] = s
	}
	if err := s.Validate(data); err != nil {
		out := failure(exitInput, "INVALID_INPUT", "Input does not match the "+name+" schema.", "Run gpcli schema "+name+" to check the expected fields.")
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			var issues []object
			// Keep diagnostic paths and keywords. Never echo rejected field
			// values, which might be credentials pasted by mistake.
			var visit func(*jsonschema.ValidationError)
			visit = func(e *jsonschema.ValidationError) {
				if len(issues) >= 32 {
					return
				}
				_, one := e.ErrorKind.(*kind.OneOf)
				if len(e.Causes) > 0 && !one {
					_, union := e.ErrorKind.(*kind.AnyOf)
					// Once a union branch matched the JSON type, diagnose that
					// branch. Avoid e.g. telling the user to supply an object
					// when their literal title was merely too long.
					matched := union && slices.ContainsFunc(e.Causes, func(c *jsonschema.ValidationError) bool {
						_, mismatch := c.ErrorKind.(*kind.Type)
						return !mismatch
					})
					for _, v := range e.Causes {
						if _, mismatch := v.ErrorKind.(*kind.Type); matched && mismatch {
							continue
						}
						visit(v)
					}
					return
				}
				path := redact(valueOr(strings.Join(e.InstanceLocation, "."), "$"))
				issues = append(issues, object{"path": path, "message": schemaIssue(e.ErrorKind)})
			}
			visit(ve)
			out.with("issues", issues)
		}
		return out
	}
	return nil
}

func schemaIssue(issue jsonschema.ErrorKind) string {
	switch v := issue.(type) {
	case *kind.MaxLength:
		return fmt.Sprintf("Use up to %d characters (got %d).", v.Want, v.Got)
	case *kind.MinLength:
		return fmt.Sprintf("Use at least %d characters.", v.Want)
	case *kind.Type:
		return "Expected " + strings.Join(v.Want, " or ") + "."
	case *kind.MaxItems:
		return fmt.Sprintf("Use at most %d entries.", v.Want)
	case *kind.MinItems:
		return fmt.Sprintf("Supply at least %d entries.", v.Want)
	case *kind.UniqueItems:
		return "Remove duplicate entries."
	case *kind.MinProperties:
		return "Specify at least one field."
	case *kind.Required:
		return "Missing " + strings.Join(v.Missing, ", ") + "."
	case *kind.DependentRequired:
		return v.Prop + " requires " + strings.Join(v.Missing, ", ") + "."
	case *kind.Const:
		return fmt.Sprintf("Expected %v.", v.Want)
	case *kind.Enum:
		return "Choose one of " + display(v.Want) + "."
	case *kind.Format:
		return "Expected a valid " + v.Want + "."
	case *kind.AdditionalProperties:
		return "Unknown field " + redact(strings.Join(ordered(v.Properties), ", ")) + "."
	case *kind.OneOf:
		return "Choose either artifact or versionCodes."
	case *kind.Pattern:
		return "Check the required format."
	}
	return "Check " + valueOr(strings.Join(issue.KeywordPath(), "."), "value") + "."
}

type manifest struct {
	Package  string                  `json:"packageName"`
	Details  map[string]string       `json:"details"`
	Listings map[string]listingInput `json:"listings"`
	Testing  map[string]testSettings `json:"testing"`
	Release  *releaseInput           `json:"release"`
	Review   string                  `json:"review"`
}

type listingInput struct {
	Title  *textSource          `json:"title"`
	Short  *textSource          `json:"shortDescription"`
	Full   *textSource          `json:"fullDescription"`
	Video  string               `json:"video"`
	Images map[string]imageList `json:"images"`
}

type testSettings struct {
	Create bool     `json:"createClosedTrack,omitempty"`
	Groups []string `json:"googleGroups,omitempty"`
}

type targeting struct {
	Countries []string `json:"countries"`
	Rest      *bool    `json:"includeRestOfWorld,omitempty"`
}

type releaseInput struct {
	Track    string                `json:"track"`
	Status   string                `json:"status"`
	Artifact string                `json:"artifact"`
	Versions codes                 `json:"versionCodes"`
	Retain   codes                 `json:"retainVersionCodes"`
	Name     string                `json:"name"`
	Notes    map[string]textSource `json:"releaseNotes"`
	Fraction *float64              `json:"userFraction"`
	Priority *int                  `json:"inAppUpdatePriority"`
	Target   *targeting            `json:"countryTargeting"`
	Mapping  string                `json:"mapping"`
	Symbols  string                `json:"nativeSymbols"`
}

type codes []string

func (c *codes) UnmarshalJSON(b []byte) error {
	var items []any
	if err := json.Unmarshal(b, &items); err != nil {
		return err
	}
	*c = make(codes, len(items))
	for i, item := range items {
		switch v := item.(type) {
		case string:
			(*c)[i] = v
		case float64:
			(*c)[i] = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			return invalid("versionCodes", "Expected numeric version codes.")
		}
	}
	return nil
}

func (a *App) parseManifest(raw any) (manifest, error) {
	var m manifest
	data, err := normalized(raw)
	if err != nil {
		return m, err
	}
	if err = a.validateSchema("manifest", data); err != nil {
		return m, err
	}
	if err = convert(data, &m); err != nil {
		return m, invalid("manifest", "Invalid manifest value.")
	}
	if m.Testing == nil {
		m.Testing = map[string]testSettings{}
	}
	m.Review = valueOr(m.Review, "submit")
	if lang := m.Details["defaultLanguage"]; lang != "" && !validLanguage(lang) {
		return m, invalid("details.defaultLanguage", "Use a valid Play language code.")
	}
	if phone := m.Details["contactPhone"]; phone != "" && !singleLine(phone) {
		return m, invalid("details.contactPhone", "Use a single line.")
	}
	if u := m.Details["contactWebsite"]; u != "" && !validURL(u, false) {
		return m, invalid("details.contactWebsite", "Expected an HTTP(S) URL with no credentials.")
	}
	for _, lang := range sorted(m.Listings) {
		listing := m.Listings[lang]
		if !validLanguage(lang) {
			return m, invalid("listings."+lang, "Use a valid Play language code.")
		}
		if listing.Video != "" && !validURL(listing.Video, true) {
			return m, invalid("listings."+lang+".video", "Use a YouTube URL without credentials.")
		}
	}
	for _, track := range sorted(m.Testing) {
		t := m.Testing[track]
		if !validTrack(track) || production(track) || (t.Create && reservedTrack.MatchString(track)) {
			return m, invalid("testing."+track, "Use a testing track. Choose a custom name when creating a track.")
		}
		if t.Create && strings.Contains(track, ":") && !newFormFactor.MatchString(track) {
			return m, invalid("testing."+track, "Only wear: and automotive: are supported for new form-factor tracks.")
		}
		groups := slices.Clone(t.Groups)
		for i := range groups {
			groups[i] = strings.ToLower(groups[i])
		}
		if !unique(groups) {
			return m, invalid("testing."+track+".googleGroups", "Duplicate Google Group.")
		}
	}
	if r := m.Release; r != nil {
		if !validTrack(r.Track) {
			return m, invalid("release.track", "Invalid track name.")
		}
		if r.Name != "" && !singleLine(r.Name) {
			return m, invalid("release.name", "Expected a single line.")
		}
		if r.Status == "halted" && r.Artifact != "" {
			return m, invalid("release.status", "Use versionCodes to halt an active release.")
		}
		for _, v := range slices.Concat(r.Versions, r.Retain) {
			if !validVersion(v) {
				return m, invalid("release.versionCodes", "Use version codes from 1 through 2100000000.")
			}
		}
		if !unique(r.Versions) || !unique(r.Retain) {
			return m, invalid("release.versionCodes", "Duplicate version code.")
		}
		if r.Target != nil && (!production(r.Track) || r.Status != "inProgress" || !unique(r.Target.Countries)) {
			return m, invalid("release.countryTargeting", "Use distinct countries in a staged production release.")
		}
		for _, lang := range sorted(r.Notes) {
			if !validLanguage(lang) {
				return m, invalid("release.releaseNotes."+lang, "Use a valid Play language code.")
			}
		}
		for k, p := range map[string]string{"artifact": r.Artifact, "mapping": r.Mapping, "nativeSymbols": r.Symbols} {
			if p != "" && !singleLine(p) {
				return m, invalid(fmt.Sprintf("release.%s", k), "Use a valid file path.")
			}
		}
	}
	return m, nil
}

func (a *App) loadManifest(file string) (manifest, error) {
	raw, err := a.readJSON(file)
	if err != nil {
		return manifest{}, err
	}
	return a.parseManifest(raw)
}
