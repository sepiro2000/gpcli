package cli

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	developerID    = regexp.MustCompile(`^[0-9]{1,25}$`)
	serviceAccount = regexp.MustCompile(`^([a-z][a-z0-9-]{4,28}[a-z0-9])@([a-z][a-z0-9-]{4,28}[a-z0-9])\.iam\.gserviceaccount\.com$`)
)

func requiredPermissions(m manifest, content bool) []string {
	permissions := []string{"CAN_VIEW_NON_FINANCIAL_DATA"}
	if len(m.Details) > 0 || len(m.Listings) > 0 {
		permissions = append(permissions, "CAN_MANAGE_PUBLIC_LISTING")
	}
	if len(m.Testing) > 0 {
		permissions = append(permissions, "CAN_MANAGE_TRACK_USERS")
	}
	if m.Release != nil {
		perm := "CAN_MANAGE_TRACK_APKS"
		if production(m.Release.Track) {
			perm = "CAN_MANAGE_PUBLIC_APKS"
		}
		permissions = append(permissions, perm)
	}
	if content {
		permissions = append(permissions, "CAN_MANAGE_APP_CONTENT")
	}
	slices.Sort(permissions)
	return permissions
}

type provisioning struct {
	email, developer, pkg string
	permissions, changes  []string
}

func (a *App) setup(ctx context.Context, o args, m manifest) (object, error) {
	p := provisioning{email: o.flags["service-account"], developer: o.flags["developer-id"], pkg: m.Package, changes: []string{},
		permissions: requiredPermissions(m, o.has("grant-content"))}
	if !developerID.MatchString(p.developer) {
		return nil, invalid("developer-id", "Use the numeric Google Play developer ID.")
	}
	parts := serviceAccount.FindStringSubmatch(p.email)
	if parts == nil {
		return nil, invalid("service-account", "Use a user-managed Google service account email.")
	}
	target := object{"operation": "setup", "packageName": p.pkg, "developerId": p.developer, "email": p.email, "permissions": p.permissions}
	if o.has("provision-cloud") {
		target["cloud"] = object{"projectId": parts[2], "services": services}
	}
	id, err := digest(target)
	if err != nil {
		return nil, err
	}
	if err = pin(id, o.flags["expect"], "planId"); err != nil {
		return nil, err
	}
	delete(target, "operation")
	target["planId"] = id
	public := slices.Contains(p.permissions, "CAN_MANAGE_PUBLIC_APKS")
	if o.has("dry-run") {
		required := []string{"--confirm " + p.pkg, "--expect " + id}
		if public {
			required = append(required, "--allow-production")
		}
		target["state"], target["requires"] = "previewed", required
		target["warnings"] = []string{"Administrative operation outside edits. This may invite a service account and extend its permissions. No keys or Cloud IAM grants are created."}
		return target, nil
	}
	if err = confirm(p.pkg, o.flags["confirm"]); err != nil {
		return nil, err
	}
	if !o.has("expect") {
		return nil, invalid("expect", "Review setup --dry-run first, then provide its planId via --expect.")
	}
	if public && !o.has("allow-production") {
		return nil, conflict("PRODUCTION_GUARD", "Granting production access requires --allow-production.", "Check the requested app permissions.")
	}
	if o.has("provision-cloud") {
		if err := p.provision(a.client(ctx, true), parts[2], parts[1]); err != nil {
			return nil, asFailure(err).with("completedSteps", p.changes)
		}
	}
	state, err := p.grant(a.client(ctx, false))
	if err != nil {
		return nil, asFailure(err).with("completedSteps", p.changes)
	}
	target["changes"], target["accessState"], target["state"] = p.changes, state, "unchanged"
	if len(p.changes) > 0 {
		target["state"] = "configured"
	}
	target["next"] = "Use the publisher identity for normal commands. Verify propagation with gpcli doctor --online --manifest gpcli.json."
	return target, nil
}

// Return only the selected user. Other identities and developer-wide grants
// must not appear in setup output or diagnostics.
func (c *client) findUser(path, email string) (object, error) {
	seen := map[string]bool{}
	target := path
	for {
		page, err := c.get(target)
		if err != nil {
			return nil, err
		}
		users, err := records(page, "users")
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			if strings.EqualFold(str(u, "email"), email) {
				return u, nil
			}
		}
		token := str(page, "nextPageToken")
		if token == "" {
			return nil, nil
		}
		if seen[token] {
			return nil, conflict("INVALID_PAGE", "Repeated Play user list pagination token.", "")
		}
		seen[token] = true
		target = path + "?pageToken=" + url.QueryEscape(token)
	}
}

func (p *provisioning) grant(c *client) (string, error) {
	users := "developers/" + p.developer + "/users"
	path := "/androidpublisher/v3/" + users
	name := users + "/" + p.email
	user, err := c.findUser(path, p.email)
	if err != nil {
		return "", err
	}
	if user == nil {
		user, err = c.call("POST", path, object{"name": name, "email": p.email})
		if err != nil {
			return "", uncertain(err, "Play service account invitation")
		}
		p.changes = append(p.changes, "invited service account")
	}
	state := str(user, "accessState")
	if str(user, "email") != p.email || user["partial"] == true || (state != "ACCESS_GRANTED" && state != "INVITED") {
		return "", conflict("ACCOUNT_REVIEW_REQUIRED", "Play user access is partial, expired or unconfirmed.", "Review the service account in Play Console before making permission changes.")
	}
	grants, err := records(user, "grants")
	if err != nil {
		return "", err
	}
	grantName := name + "/grants/" + p.pkg
	var existing object
	for _, g := range grants {
		if str(g, "packageName") != p.pkg {
			continue
		}
		if str(g, "name") != grantName || existing != nil {
			return "", conflict("GRANT_MISMATCH", "Unexpected package grant ID.", "Verify the app in Play Console.")
		}
		existing = g
	}
	current, err := stringList(existing, "appLevelPermissions")
	if err != nil {
		return "", err
	}
	missing := []string{}
	for _, permission := range p.permissions {
		if !slices.Contains(current, permission) {
			missing = append(missing, permission)
		}
	}
	if len(missing) == 0 || slices.Contains(current, "CAN_MANAGE_PERMISSIONS") {
		return state, nil
	}
	merged := slices.Compact(ordered(slices.Concat(current, missing)))
	grantPath := path + "/" + segment(p.email) + "/grants"
	method := "POST"
	if existing != nil {
		method = "PATCH"
		grantPath += "/" + segment(p.pkg) + "?updateMask=appLevelPermissions"
	}
	result, err := c.call(method, grantPath, object{"name": grantName, "packageName": p.pkg, "appLevelPermissions": merged})
	if err != nil {
		return "", uncertain(err, "app permission update")
	}
	got, err := stringList(result, "appLevelPermissions")
	if err != nil || str(result, "packageName") != p.pkg || slices.ContainsFunc(merged, func(perm string) bool { return !slices.Contains(got, perm) }) {
		return "", failure(exitUnknown, "OUTCOME_UNKNOWN", "Play did not confirm the intended app grant.", "Verify access in Play Console before retrying.")
	}
	for _, perm := range missing {
		p.changes = append(p.changes, "granted "+perm)
	}
	return state, nil
}
