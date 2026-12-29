package cli

import (
	"slices"
	"testing"
)

func TestRolloutHaltAndPromote(t *testing.T) {
	h := newHarness(t)
	get := "GET " + editPath + "/tracks/production"
	put := "PUT " + editPath + "/tracks/production"
	write := []string{"publish", "--package", testPackage, "--track", "production", "--confirm", testPackage, "--allow-production"}
	build := h.fixture("test.apk")
	binary := object{"versionCode": 2345, "binary": object{"sha256": hashBytes(readBytes(t, build))}}
	initial := h.script(
		okAt(openRequest, editOK), okAt(get, object{"track": "production", "releases": []object{{"status": "completed", "versionCodes": []string{"25"}}}}),
		okAt("GET "+editPath+"/apks", object{}), okAt("POST /upload"+editPath+"/apks", binary),
		okAt(put, object{}), okAt(validationRequest, editOK), okAt(commitRequest, editOK),
	)
	rollout := append(slices.Clone(write), "--artifact", build, "--status", "inProgress", "--user-fraction", "0.05", "--language", "en-US", "--release-notes", "Changes")
	h.ok(rollout...)
	release := rows((*initial)[4].body, "releases")[0]
	match(t, release["userFraction"], 0.05)
	match(t, release["versionCodes"], []any{"2345"})
	match(t, (*initial)[3].headers.Get("Content-Type"), "application/vnd.android.package-archive")
	release["name"] = "2.3.45"
	release["countryTargeting"] = object{"countries": []string{"US", "KR"}}
	active := object{"track": "production", "releases": []object{release}}
	h.script(okAt(openRequest, editOK), okAt(get, active), okAt("GET "+editPath+"/apks", object{"apks": []object{binary}}), okAt(discardRequest, nil))
	match(t, h.ok(rollout...)["state"], "unchanged")
	stopped := h.script(okAt(openRequest, editOK), okAt(get, active), okAt(put, object{}), okAt(validationRequest, editOK), okAt(commitRequest, editOK))
	halt := append(slices.Clone(write), "--version-code", fixtureVersion, "--status", "halted", "--language", "ko-KR", "--release-notes", "변경")
	h.ok(halt...)
	after := rows((*stopped)[2].body, "releases")[0]
	match(t, after["status"], "halted")
	match(t, after["name"], "2.3.45")
	match(t, after["countryTargeting"], nil)
	match(t, after["userFraction"], 0.05)
	match(t, len(rows(after, "releaseNotes")), 2)
	h.script(okAt(openRequest, editOK), okAt(get, object{}), okAt(discardRequest, nil))
	h.failure(4, "NO_ACTIVE_RELEASE", halt...)
	h.script(okAt(openRequest, editOK), okAt(get, active), okAt(discardRequest, nil))
	h.failure(4, "REPLACE_GUARD", append(slices.Clone(write), "--version-code", "999", "--status", "completed")...)
	complete := h.script(okAt(openRequest, editOK), okAt(get, active), okAt(put, object{}), okAt(validationRequest, editOK), okAt(commitRequest, editOK))
	h.ok(append(slices.Clone(write), "--version-code", fixtureVersion, "--status", "completed")...)
	match(t, rows((*complete)[2].body, "releases")[0]["userFraction"], nil)
	for _, test := range []struct {
		version int
		status  int
		code    string
	}{{123, 5, "VERSION_MISMATCH"}, {2345, 4, "VERSION_CONFLICT"}} {
		h.script(okAt(openRequest, editOK), okAt(get, object{}), okAt("GET "+editPath+"/apks", object{}),
			okAt("POST /upload"+editPath+"/apks", object{"versionCode": test.version, "binary": object{"sha256": "bad"}}), okAt(discardRequest, nil))
		h.failure(test.status, test.code, rollout...)
	}
}

func TestTrackAliasesAndTesterSafety(t *testing.T) {
	h := newHarness(t)
	tracks := object{"tracks": []object{{"track": "internal"}, {"track": "wear:qa"}}}
	trackPath := editPath + "/tracks/wear:qa"
	testerPath := editPath + "/testers/wear:qa"
	read := []exchange{okAt(openRequest, editOK), okAt(tracksRequest, tracks), okAt("GET "+testerPath, object{"googleGroups": []string{"previous@example.org"}}), okAt("GET "+trackPath, object{})}
	input := manifestJSON(t, object{
		"release": object{"status": "draft", "track": "wear:internal", "versionCodes": []string{"44"}},
		"testing": object{"wear:internal": object{"googleGroups": []string{"New@example.org"}}},
	})
	putFile(t, "gpcli.json", []byte(input))
	noWrites := append(slices.Clone(read), okAt(discardRequest, nil))
	h.script(noWrites...)
	diff := h.ok("diff")
	match(t, diff["track"], "wear:qa")
	match(t, nested(diff, "trackAliases")["wear:internal"], "wear:qa")
	match(t, rows(diff, "changes")[0]["replace"], true)
	cmd := []string{"publish", "--confirm", testPackage}
	h.script(noWrites...)
	h.failure(4, "TRACK_ALIAS_GUARD", cmd...)
	cmd = append(cmd, "--expect-diff", str(diff, "diffId"))
	h.script(noWrites...)
	h.failure(4, "REPLACE_GUARD", cmd...)
	h.script(append(slices.Clone(read), okAt("PUT "+testerPath, object{}), okAt("PUT "+trackPath, object{}), okAt(validationRequest, editOK), okAt(commitRequest, editOK))...)
	match(t, h.ok(append(cmd, "--allow-replace")...)["state"], "committed")
	input = manifestJSON(t, object{"testing": object{
		"wear:internal": object{"googleGroups": []string{"b@example.org"}},
		"wear:qa":       object{"googleGroups": []string{"a@example.org"}},
	}})
	h.script(read[0], read[1], okAt(discardRequest, nil))
	match(t, h.run(input, 4, "diff", "-m", "-")["code"], "TRACK_COLLISION")
	match(t, selectTrack("qa", []object{{"track": "internal"}, {"track": "qa"}}), "qa")
	match(t, selectTrack("wear:internal", []object{{"track": "qa"}}), "wear:internal")
}
