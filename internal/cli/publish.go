package cli

import (
	"context"
	"slices"
)

type action struct {
	change object
	apply  func() error
}

// Keep planning separate from applying. All reads, comparisons and guards
// must succeed before any listing, release, tester or upload request starts.
type staging struct {
	*edit
	root     string
	actions  []action
	creating map[string]bool
	warnings []string
}

func (s *staging) add(change object, apply func() error) {
	s.actions = append(s.actions, action{change, apply})
}

func (s *staging) queue(change object, method, target string, body any) {
	s.add(change, func() error { return s.write(method, target, body) })
}

func (a *App) runEdit(ctx context.Context, o args, p plan, root string) (object, error) {
	if o.command == "publish" {
		if err := confirm(p.Package, o.flags["confirm"]); err != nil {
			return nil, err
		}
		if p.Release != nil && production(p.Release.Track) && !o.has("allow-production") {
			return nil, conflict("PRODUCTION_GUARD", "Production changes require --allow-production.", "Check the track, release status and user fraction.")
		}
	}
	c := a.client(ctx, false)
	return c.withEdit(p.Package, func(e *edit) (object, error) {
		resolved, aliases, err := e.resolveTracks(p)
		if err != nil {
			return nil, err
		}
		s := staging{edit: e, root: root, creating: map[string]bool{}, warnings: slices.Clone(p.Warnings)}
		for _, id := range sorted(aliases) {
			s.warnings = append(s.warnings, "Google Play lists "+aliases[id]+" in place of "+id+". Check the resolved ID before publishing.")
		}
		if err = s.testingActions(resolved.Testing); err != nil {
			return nil, err
		}
		if err = s.storeActions(p); err != nil {
			return nil, err
		}
		if resolved.Release != nil {
			if err = s.releaseActions(resolved.Release); err != nil {
				return nil, err
			}
		}
		return s.finish(o, resolved, aliases)
	})
}

func (s *staging) finish(o args, p plan, aliases map[string]string) (object, error) {
	changes := make([]object, 0, len(s.actions))
	var replacements []string
	for _, a := range s.actions {
		changes = append(changes, a.change)
		if a.change["replace"] == true {
			replacements = append(replacements, str(a.change, "target"))
		}
	}
	diffID, err := digest(object{"planId": p.ID, "changes": changes, "aliases": aliases})
	if err != nil {
		return nil, err
	}
	if err = pin(diffID, o.flags["expect-diff"], "diffId"); err != nil {
		return nil, err
	}
	requires := slices.Clone(p.Requires)
	if len(replacements) > 0 {
		requires = append(requires, "--allow-replace")
	}
	if len(aliases) > 0 && len(changes) > 0 {
		requires = append(requires, "--expect-diff "+diffID)
	}
	result := object{
		"packageName": p.Package, "planId": p.ID, "diffId": diffID, "review": p.Review,
		"requires": requires, "changes": changes, "warnings": s.warnings, "editId": s.id,
		"committed": false, "state": "previewed",
	}
	if p.Release != nil {
		result["track"] = p.Release.Track
		result["versionCodes"] = p.Release.Body.Codes
	}
	if len(aliases) > 0 {
		result["trackAliases"] = aliases
	}
	if o.command == "diff" {
		return result, nil
	}
	if o.command == "publish" {
		if len(changes) == 0 {
			result["state"] = "unchanged"
			return result, nil
		}
		if len(aliases) > 0 && !o.has("expect-diff") {
			return nil, conflict("TRACK_ALIAS_GUARD", "The selected internal track has another ID on Google Play.", "Check diff and use the actual track ID, or pin the reviewed --expect-diff.").with("trackAliases", aliases).with("diffId", diffID)
		}
		if len(replacements) > 0 && !o.has("allow-replace") {
			return nil, conflict("REPLACE_GUARD", "This change replaces existing assets, tester access or an active release.", "Review diff, then pass --allow-replace and --expect-diff with the reviewed diffId.").with("replacements", replacements).with("diffId", diffID)
		}
	}
	for _, action := range s.actions {
		if err = action.apply(); err != nil {
			return nil, asFailure(err).with("step", action.change["operation"]).with("target", action.change["target"])
		}
	}
	if err = s.validate(); err != nil {
		return nil, err
	}
	if o.command == "validate" {
		result["state"] = "validated"
		return result, nil
	}
	if err = s.commit(p.Review); err != nil {
		return nil, err
	}
	result["committed"], result["state"] = true, "committed"
	return result, nil
}
