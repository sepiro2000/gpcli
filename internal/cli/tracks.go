package cli

import (
	"slices"
	"strings"
)

func alternateTrack(track string) string {
	prefix := track[:strings.LastIndex(track, ":")+1]
	switch track[len(prefix):] {
	case "internal":
		return prefix + "qa"
	case "qa":
		return prefix + "internal"
	}
	return ""
}

func selectTrack(id string, tracks []object) string {
	other := alternateTrack(id)
	if other == "" {
		return id
	}
	found := false
	for _, t := range tracks {
		if str(t, "track") == id {
			return id
		}
		if str(t, "track") == other {
			found = true
		}
	}
	if found {
		return other
	}
	return id
}

// Prefer exact IDs. Only resolve the internal/qa pair for the same form
// factor, and surface all aliases for review before a real publish.
func (e *edit) resolveTracks(p plan) (plan, map[string]string, error) {
	aliases := map[string]string{}
	ids := sorted(p.Testing)
	if p.Release != nil && !slices.Contains(ids, p.Release.Track) {
		ids = append(ids, p.Release.Track)
	}
	if !slices.ContainsFunc(ids, func(id string) bool { return alternateTrack(id) != "" }) {
		return p, aliases, nil
	}
	tracks, err := e.list("tracks", "tracks")
	if err != nil {
		return p, nil, err
	}
	for _, id := range ids {
		actual := selectTrack(id, tracks)
		if id == actual {
			continue
		}
		if slices.Contains(ids, actual) {
			return p, nil, conflict("TRACK_COLLISION", "Two requested tracks map to the same Google Play ID.", "Use the actual track ID consistently throughout the manifest.").with("requested", id).with("actual", actual)
		}
		aliases[id] = actual
	}
	mapped := map[string]testSettings{}
	for id, config := range p.Testing {
		mapped[valueOr(aliases[id], id)] = config
	}
	p.Testing = mapped
	if p.Release != nil {
		release := *p.Release
		release.Track = valueOr(aliases[release.Track], release.Track)
		p.Release = &release
	}
	return p, aliases, nil
}
