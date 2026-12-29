package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const detailsGet = "GET " + editPath + "/details"
const detailsPatch = "PATCH " + editPath + "/details"

func TestCommitOutcomeAndCleanup(t *testing.T) {
	h := newHarness(t)
	cmd := []string{"publish", "--package", testPackage, "--contact-email", "team@example.org", "--confirm", testPackage}
	before := []exchange{
		okAt(openRequest, editOK), okAt(detailsGet, object{}), okAt(detailsPatch, object{}), okAt(validationRequest, editOK),
	}
	for _, res := range []reply{
		failed(503, "temporary"), failed(408, "timeout"), ack(object{"id": "wrong"}), ack([]byte("bad json")), {err: errors.New("private-session-id")},
	} {
		h.script(append(slices.Clone(before), exchange{commitRequest, res})...)
		failure := h.failure(7, "OUTCOME_UNKNOWN", cmd...)
		match(t, failure["retryable"], false)
		match(t, nested(failure, "details")["editState"], "unknown")
	}
	h.script(append(slices.Clone(before), exchange{commitRequest, failed(400, "CHANGES_ALREADY_IN_REVIEW")}, okAt(discardRequest, nil))...)
	match(t, nested(h.failure(4, "IN_REVIEW", cmd...), "details")["editState"], "discarded")
	h.script(append(slices.Clone(before), exchange{commitRequest, failed(429, "rateLimitExceeded")}, okAt(discardRequest, nil))...)
	match(t, h.failure(6, "SERVICE_UNAVAILABLE", cmd...)["retryable"], true)
	h.script(before[0], before[1], before[2], okAt(validationRequest, object{"id": "other"}), okAt(discardRequest, nil))
	match(t, nested(h.failure(5, "INVALID_RESPONSE", cmd...), "details")["editState"], "discarded")
	h.script(before[0], before[1], exchange{detailsPatch, failed(409, "stale")}, exchange{discardRequest, failed(403, "noAccess")})
	failure := h.failure(4, "EDIT_CONFLICT", cmd...)
	match(t, nested(failure, "details")["cleanup"], "ACCESS_DENIED")
	match(t, nested(failure, "details")["editState"], "open")
	h.script(before[0], before[1], exchange{discardRequest, failed(500, "error")})
	h.failure(5, "CLEANUP_FAILED", "diff", "--package", testPackage, "--contact-email", "team@example.org")
	h.script(before[0], before[1], exchange{discardRequest, failed(404, "expired")})
	h.ok("diff", "--package", testPackage, "--contact-email", "team@example.org")
	h.script(okAt(openRequest, object{"id": "../unsafe"}))
	h.failure(5, "INVALID_RESPONSE", cmd...)
	if locked, _ := filepath.Glob("gpcli-*.lock"); len(locked) > 0 {
		t.Fatalf("stale locks %v", locked)
	}
}

func TestEditLockAndCancellation(t *testing.T) {
	h := newHarness(t)
	unlock, err := lockPackage(testPackage)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"diff", "--package", testPackage, "--contact-email", "team@example.org"}
	h.failure(4, "EDIT_BUSY", args...)
	if err = unlock(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cleaned := false
	h.serve(func(c call) reply {
		switch c.key {
		case openRequest:
			return ack(editOK)
		case detailsGet:
			cancel()
			return reply{err: context.Canceled}
		case discardRequest:
			cleaned = true
			return ack(object{})
		default:
			t.Fatal(c.key)
			return ack(nil)
		}
	})
	rc, output, _ := h.invoke(ctx, "", false, args...)
	match(t, rc, 130)
	match(t, cleaned, true)
	contains(t, output, "INTERRUPTED", `"editState":"discarded"`)
	unlock, err = lockPackage(testPackage)
	if err != nil {
		t.Fatal(err)
	}
	if err = unlock(); err != nil {
		t.Fatal(err)
	}
}

func TestInspectExportCopyOnly(t *testing.T) {
	h := newHarness(t)
	details := object{"contactEmail": "studio@example.org", "defaultLanguage": "ko-KR", "other": "ignored"}
	tracks := object{"tracks": []object{{"track": "qa", "releases": []object{{"status": "completed", "versionCodes": []string{"15"}}}}}}
	prelude := []exchange{okAt(openRequest, editOK), okAt(detailsGet, details), okAt(listingsRequest, existingListing), okAt(tracksRequest, tracks)}
	script := slices.Clone(prelude)
	for _, kind := range imageTypes {
		data := object{}
		if kind == "icon" {
			data["images"] = []object{{"url": "https://example.org/icon.png"}}
		}
		script = append(script, okAt("GET "+editPath+"/listings/ko-KR/"+kind, data))
	}
	script = append(script,
		okAt("GET "+editPath+"/bundles", object{"bundles": []object{{"versionCode": 15}}}),
		okAt("GET "+editPath+"/apks", object{}),
		okAt("GET "+editPath+"/testers/qa", object{"googleGroups": []string{"group@example.org"}}),
		okAt("GET "+editPath+"/countryAvailability/qa", object{"countries": []object{{"countryCode": "KR"}}}),
		okAt(discardRequest, nil))
	h.script(script...)
	args := []string{"inspect", "--package", testPackage, "--artifacts", "--images", "--testers", "internal", "--countries", "internal", "--out", "store.json"}
	result := h.ok(args...)
	match(t, nested(result, "testers")["track"], "qa")
	match(t, len(rows(result, "images")), 1)
	export := nested(result, "metadata")
	manifest := nested(export, "manifest")
	if manifest["release"] != nil || manifest["testing"] != nil || nested(manifest, "details")["other"] != nil {
		t.Fatal(manifest)
	}
	match(t, export["planId"], h.ok("plan", "-m", "store.json")["planId"])
	h.failure(4, "FILE_EXISTS", args...)
	h.script(script...)
	args[len(args)-1] = "copy.json"
	rc, text, _ := h.invoke(t.Context(), "", true, args...)
	match(t, rc, 0)
	contains(t, text, "qa", "contactEmail", "copy.json", "icon.png", "group@example.org", "KR")
	h.script(append(slices.Clone(prelude), okAt(discardRequest, nil))...)
	rc, text, _ = h.invoke(t.Context(), "", true, "inspect", "--package", testPackage, "--out", "-")
	match(t, rc, 0)
	h.run(text, 0, "plan", "-m", "-")
	bad := object{"listings": []object{{"language": "en-US", "title": object{"file": "credential.json"}}}}
	h.script(prelude[0], prelude[1], okAt(listingsRequest, bad), prelude[3], okAt(discardRequest, nil))
	h.failure(2, "INVALID_INPUT", "inspect", "--package", testPackage, "--out", "bad.json")
	if _, err := os.Stat("bad.json"); !os.IsNotExist(err) {
		t.Fatal("unexpected exported file")
	}
}
