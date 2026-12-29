package cli

import (
	"slices"
	"strings"
	"testing"
)

const devID = "1234567890123456789"
const serviceEmail = "gpcli-agent@my-project.iam.gserviceaccount.com"
const usersName = "developers/" + devID + "/users"
const userPath = "/androidpublisher/v3/" + usersName
const grantsPath = userPath + "/" + serviceEmail + "/grants"
const grantName = usersName + "/" + serviceEmail + "/grants/" + testPackage

func TestSetupDryRunAndAuthorization(t *testing.T) {
	h := newHarness(t)
	preview := []string{"setup", "-m", h.example("store.json"), "--developer-id", devID, "--service-account", serviceEmail, "--provision-cloud", "--dry-run"}
	p := h.ok(preview...)
	match(t, p["planId"], "413eb3bfeff543d3e5a3130689c35fdc4b18a9e52ae891fb072ae06af10522b8")
	match(t, p["permissions"], []any{"CAN_MANAGE_PUBLIC_LISTING", "CAN_VIEW_NON_FINANCIAL_DATA"})
	deployment := []string{"setup", "-m", h.example("rollout.json"), "--developer-id", devID, "--service-account", serviceEmail, "--grant-content"}
	q := h.ok(append(slices.Clone(deployment), "--dry-run")...)
	match(t, q["permissions"], []any{"CAN_MANAGE_APP_CONTENT", "CAN_MANAGE_PUBLIC_APKS", "CAN_VIEW_NON_FINANCIAL_DATA"})
	h.failure(4, "CONFIRM_PACKAGE", deployment...)
	deployment = append(deployment, "--confirm", "com.example.walknotebook")
	h.failure(2, "INVALID_INPUT", deployment...)
	h.failure(4, "PLAN_CHANGED", append(slices.Clone(deployment), "--expect", str(p, "planId"))...)
	h.failure(4, "PRODUCTION_GUARD", append(slices.Clone(deployment), "--expect", str(q, "planId"))...)
	for _, change := range []struct {
		index int
		value string
	}{{4, "myproject"}, {6, "me@example.org"}, {6, "user@attacker.iam.gserviceaccount.com"}} {
		cmd := slices.Clone(preview)
		cmd[change.index] = change.value
		h.failure(2, "INVALID_INPUT", cmd...)
	}
}

func TestCloudAndAppSetup(t *testing.T) {
	h := newHarness(t)
	input := manifestJSON(t, object{"release": object{"track": "internal", "versionCodes": []int{123}, "status": "draft"}, "testing": object{"alpha": object{"googleGroups": []string{"studio@example.org"}}}})
	putFile(t, "gpcli.json", []byte(input))
	cmd := []string{"setup", "--developer-id", devID, "--service-account", serviceEmail, "--provision-cloud"}
	p := h.ok(append(slices.Clone(cmd), "--dry-run")...)
	match(t, p["permissions"], []any{"CAN_MANAGE_TRACK_APKS", "CAN_MANAGE_TRACK_USERS", "CAN_VIEW_NON_FINANCIAL_DATA"})
	cmd = append(cmd, "--confirm", testPackage, "--expect", str(p, "planId"))
	project := okAt("GET /v1/projects/my-project", object{"projectId": "my-project", "projectNumber": "123"})
	services := "/v1/projects/123/services/"
	play := services + "androidpublisher.googleapis.com"
	iamEnabled := okAt("GET "+services+"iam.googleapis.com", object{"state": "ENABLED"})
	accounts := "/v1/projects/my-project/serviceAccounts"
	sa := object{"email": serviceEmail}
	user := object{"email": serviceEmail, "accessState": "ACCESS_GRANTED", "grants": []object{}}
	grant := object{"name": grantName, "packageName": testPackage, "appLevelPermissions": p["permissions"]}
	calls := h.script(
		project, okAt("GET "+play, object{"state": "DISABLED"}), okAt("POST "+play+":enable", object{"name": "operations/acf.123-xyz"}),
		okAt("GET /v1/operations/acf.123-xyz", object{"done": true}), iamEnabled,
		exchange{"GET " + accounts + "/" + serviceEmail, failed(404, "notFound")}, okAt("POST "+accounts, sa),
		okAt("GET "+userPath, object{}), okAt("POST "+userPath, user), okAt("POST "+grantsPath, grant),
	)
	applied := h.ok(cmd...)
	match(t, applied["state"], "configured")
	match(t, (*calls)[0].host, "cloudresourcemanager.googleapis.com")
	match(t, (*calls)[2].host, "serviceusage.googleapis.com")
	match(t, (*calls)[6].host, "iam.googleapis.com")
	match(t, (*calls)[6].body["accountId"], "gpcli-agent")
	match(t, (*calls)[9].body, grant)
	user["grants"] = []object{grant}
	h.script(project, okAt("GET "+play, object{"state": "ENABLED"}), iamEnabled, okAt("GET "+accounts+"/"+serviceEmail, sa), okAt("GET "+userPath, object{"users": []object{user}}))
	match(t, h.ok(cmd...)["state"], "unchanged")
	h.script(project, okAt("GET "+play, object{"state": "DISABLED"}), okAt("POST "+play+":enable", object{"name": "operations/../../wrong"}))
	h.failure(7, "OUTCOME_UNKNOWN", cmd...)
	h.script(okAt("GET /v1/projects/my-project", object{"projectId": "other", "projectNumber": "123"}))
	h.failure(4, "PROJECT_MISMATCH", cmd...)
	t.Setenv("GPCLI_CLOUD_ACCESS_TOKEN", "bad token")
	h.failure(3, "CLOUD_AUTH_FAILED", cmd...)
}

func TestSetupOnlyAddsMissingPermissions(t *testing.T) {
	h := newHarness(t)
	putFile(t, "gpcli.json", []byte(manifestJSON(t, object{"details": object{"contactEmail": "hello@example.org"}})))
	args := []string{"setup", "--developer-id", devID, "--service-account", serviceEmail}
	p := h.ok(append(slices.Clone(args), "--dry-run")...)
	args = append(args, "--confirm", testPackage, "--expect", str(p, "planId"))
	grant := object{"name": grantName, "packageName": testPackage, "appLevelPermissions": []string{"CAN_REPLY_TO_REVIEWS", "CAN_VIEW_NON_FINANCIAL_DATA"}}
	user := object{"email": serviceEmail, "accessState": "INVITED", "grants": []object{grant}}
	page := object{"users": []object{user}}
	first := object{"users": []object{{"email": "private@example.org"}}, "nextPageToken": "a+b"}
	full := object{"name": grantName, "packageName": testPackage, "appLevelPermissions": []any{"CAN_MANAGE_PUBLIC_LISTING", "CAN_REPLY_TO_REVIEWS", "CAN_VIEW_NON_FINANCIAL_DATA"}}
	list := "GET " + userPath
	patch := "PATCH " + grantsPath + "/" + testPackage
	calls := h.script(okAt(list, first), okAt(list, page), okAt(patch, full))
	result := h.ok(args...)
	match(t, result["changes"], []any{"granted CAN_MANAGE_PUBLIC_LISTING"})
	match(t, (*calls)[1].query.Get("pageToken"), "a+b")
	match(t, (*calls)[2].query.Get("updateMask"), "appLevelPermissions")
	match(t, (*calls)[2].body, full)
	if strings.Contains(doc(t, result), "private@example.org") {
		t.Fatal("unrelated user in output")
	}
	h.script(okAt(list, first), okAt(list, first))
	h.failure(4, "INVALID_PAGE", args...)
	h.script(okAt(list, page), okAt(patch, object{}))
	h.failure(7, "OUTCOME_UNKNOWN", args...)
	user["partial"] = true
	h.script(okAt(list, page))
	h.failure(4, "ACCOUNT_REVIEW_REQUIRED", args...)
	user["partial"] = false
	grant["name"] = "unrelated"
	h.script(okAt(list, page))
	h.failure(4, "GRANT_MISMATCH", args...)
}
