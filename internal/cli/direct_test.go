package cli

import (
	"slices"
	"testing"
)

const safetyHeader = "Question ID (machine readable),Response ID (machine readable),Response value,Answer requirement,Human-friendly question label\r\n"

func TestSafetyCSVRequiresExactReview(t *testing.T) {
	h := newHarness(t)
	args := []string{"data-safety", "--package", testPackage, "--csv", "-"}
	csv := safetyHeader + "PSL_TEST,,FALSE,REQUIRED,\"two\nlines\"\r\n"
	preview := h.run(csv, 0, append(slices.Clone(args), "--dry-run")...)
	match(t, preview["answered"], float64(1))
	match(t, preview["sha256"], hashBytes([]byte(csv)))
	h.run(csv, 4, args...)
	args = append(args, "--confirm", testPackage)
	h.run(csv, 2, args...)
	args = append(args, "--expect", str(preview, "planId"))
	match(t, h.run(csv+"Q2,,TRUE,REQUIRED,Q2\r\n", 4, args...)["code"], "PLAN_CHANGED")
	submit := "POST " + testAppPath + "/dataSafety"
	calls := h.script(okAt(submit, object{}), exchange{submit, failed(500, "unknown")})
	match(t, h.run(csv, 0, args...)["state"], "submitted")
	match(t, (*calls)[0].body, object{"safetyLabels": csv})
	h.run(csv, 7, args...)
	for _, row := range []string{"", "Q,yes,FALSE,REQUIRED", "Q,yes,\"TRUE,REQUIRED,q", "Q,,,REQUIRED,q", "Q,,,OPTIONAL,q", "Q,,no,REQUIRED,q", "Q,,TRUE,REQUIRED,q\nQ,,FALSE,REQUIRED,q", "Q,x,TRUE,SINGLE_CHOICE,q\nQ,y,TRUE,SINGLE_CHOICE,q"} {
		if _, err := csvSummary(safetyHeader + row); err == nil {
			t.Fatalf("unexpected accepted row %q", row)
		}
	}
}

func TestInternalSharingDoesNotCreateAnEdit(t *testing.T) {
	h := newHarness(t)
	for format, endpoint := range map[string]string{"aab": "bundle", "apk": "apk"} {
		artifact := h.fixture("test." + format)
		cmd := []string{"share", "--artifact", artifact}
		preview := h.ok(append(slices.Clone(cmd), "--dry-run")...)
		h.failure(4, "CONFIRM_PACKAGE", cmd...)
		cmd = append(cmd, "--confirm", testPackage, "--expect", str(preview, "planId"))
		path := "POST /upload" + api + "/internalappsharing/" + testPackage + "/artifacts/" + endpoint
		success := object{"downloadUrl": "https://play.google.com/apps/test/local", "certificateFingerprint": "fingerprint", "sha256": hashBytes(readBytes(t, artifact))}
		h.script(okAt(path, success), okAt(path, object{"downloadUrl": "https://play.google.com/apps/test/local", "sha256": "abc"}), okAt(path, object{"downloadUrl": "http://unknown.invalid"}), exchange{path, failed(502, "unknown")})
		result := h.ok(cmd...)
		match(t, result["state"], "shared")
		match(t, result["downloadUrl"], success["downloadUrl"])
		match(t, result["certificateFingerprint"], "fingerprint")
		for range 3 {
			h.failure(7, "OUTCOME_UNKNOWN", cmd...)
		}
	}
}
