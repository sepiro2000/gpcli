package cli

import (
	"encoding/base64"
	"encoding/hex"
	"slices"
	"testing"
)

const listingsRequest = "GET " + editPath + "/listings"
const tracksRequest = "GET " + editPath + "/tracks"
const shotsPath = editPath + "/listings/ko-KR/phoneScreenshots"
const shotsRequest = "GET " + shotsPath
const imageUpload = "POST /upload" + shotsPath

var existingListing = object{"listings": []object{{"language": "ko-KR", "title": "이전", "video": "https://youtu.be/abc"}}}

func TestPublishPreparedImages(t *testing.T) {
	h := newHarness(t)
	first := sampleImage(t, "b.png", 360, 720, 22, false)
	second := sampleImage(t, "a.jpg", 360, 720, 53, false)
	args := []string{"--package", testPackage, "--language", "ko-KR", "--type", "phoneScreenshots", "--file", "b.png", "--file", "a.jpg", "--title", "새 제목", "--review", "defer"}
	p := h.ok(append([]string{"plan"}, args...)...)
	firstID := object{"sha256": hashBytes(first)}
	secondID := object{"sha256": hashBytes(second)}
	read := []exchange{okAt(openRequest, editOK), okAt(listingsRequest, existingListing), okAt(shotsRequest, object{})}
	write := []exchange{
		okAt("PATCH "+editPath+"/listings/ko-KR", object{}),
		okAt(imageUpload, object{"image": firstID}), okAt(imageUpload, object{"image": secondID}),
		okAt(validationRequest, editOK),
	}
	h.script(slices.Concat(read, []exchange{okAt(discardRequest, nil)})...)
	diff := h.ok(append([]string{"diff"}, args...)...)
	match(t, diff["state"], "previewed")
	match(t, diff["planId"], p["planId"])
	operations := rows(diff, "changes")
	match(t, len(operations), 2)
	match(t, operations[0]["operation"], "listings.patch")
	match(t, operations[1]["operation"], "images.append")
	match(t, operations[1]["replace"], false)
	pinned := append(slices.Clone(args), "--expect", str(p, "planId"), "--expect-diff", str(diff, "diffId"))
	h.script(slices.Concat(read, write, []exchange{okAt(discardRequest, nil)})...)
	validated := h.ok(append([]string{"validate"}, pinned...)...)
	match(t, validated["state"], "validated")
	match(t, validated["committed"], false)
	script := h.script(slices.Concat(read, write, []exchange{okAt(commitRequest, editOK)})...)
	cmd := append([]string{"publish", "--confirm", testPackage}, pinned...)
	result := h.ok(cmd...)
	match(t, result["committed"], true)
	calls := *script
	match(t, calls[3].body, object{"language": "ko-KR", "title": "새 제목"})
	match(t, calls[4].data, first)
	match(t, calls[5].data, second)
	match(t, calls[4].headers.Get("Content-Type"), "image/png")
	match(t, calls[5].headers.Get("Content-Type"), "image/jpeg")
	match(t, calls[4].query.Get("aiGeneratedState"), "")
	match(t, calls[7].query.Get("changesInReviewBehavior"), "ERROR_IF_IN_REVIEW")
	match(t, calls[7].query.Get("changesNotSentForReview"), "true")
	current := object{"listings": []object{{"language": "ko-KR", "title": "새 제목"}}}
	digest, _ := hex.DecodeString(hashBytes(first))
	encoded := object{"sha256": base64.StdEncoding.EncodeToString(digest)}
	now := []exchange{okAt(openRequest, editOK), okAt(listingsRequest, current), okAt(shotsRequest, object{"images": []object{encoded, secondID}}), okAt(discardRequest, nil)}
	h.script(now...)
	h.failure(4, "PLAN_CHANGED", cmd...)
	h.script(now...)
	same := h.ok(append([]string{"publish", "--confirm", testPackage}, args...)...)
	match(t, same["state"], "unchanged")
	match(t, same["changes"], []any{})
	match(t, same["committed"], false)
}

func TestImageReplacementAppendAndRollback(t *testing.T) {
	h := newHarness(t)
	a := sampleImage(t, "first.png", 360, 720, 2, false)
	b := sampleImage(t, "second.png", 360, 720, 5, false)
	attested := "aiGeneratedStateNotAiGenerated"
	first := object{"sha256": hashBytes(a), "aiGeneratedState": attested}
	second := object{"sha256": hashBytes(b)}
	input := manifestJSON(t, object{"listings": object{"ko-KR": object{"images": object{"phoneScreenshots": []any{object{"file": "first.png", "aiGenerated": false}, "second.png"}}}}})
	putFile(t, "gpcli.json", []byte(input))
	read := []exchange{okAt(openRequest, editOK), okAt(listingsRequest, existingListing), okAt(shotsRequest, object{"images": []object{second, first}})}
	h.script(slices.Concat(read, []exchange{okAt(discardRequest, nil)})...)
	e := h.failure(4, "REPLACE_GUARD", "publish", "--confirm", testPackage)
	match(t, nested(e, "details")["editState"], "discarded")
	id := str(nested(e, "details"), "diffId")
	publish := []string{"publish", "--confirm", testPackage, "--allow-replace", "--expect-diff", id}
	remove := okAt("DELETE "+shotsPath, object{})
	script := h.script(slices.Concat(read, []exchange{remove, okAt(imageUpload, object{"image": first}), {imageUpload, failed(400, "badImage")}, okAt(discardRequest, nil)})...)
	e = h.failure(5, "PLAY_REJECTED", publish...)
	match(t, nested(e, "details")["step"], "images.replace")
	match(t, nested(e, "details")["editState"], "discarded")
	match(t, (*script)[4].query.Get("aiGeneratedState"), attested)
	h.script(slices.Concat(read, []exchange{remove, okAt(imageUpload, object{"image": first}), okAt(imageUpload, object{"image": second}), okAt(validationRequest, editOK), okAt(commitRequest, editOK)})...)
	match(t, h.ok(publish...)["state"], "committed")
	h.script(read[0], read[1], okAt(shotsRequest, object{"images": []object{first}}), okAt(imageUpload, object{"image": second}), okAt(validationRequest, editOK), okAt(commitRequest, editOK))
	match(t, h.ok("publish", "--confirm", testPackage)["state"], "committed")
	h.script(read[0], okAt(listingsRequest, object{}), okAt(discardRequest, object{}))
	h.failure(4, "INCOMPLETE_LISTING", "diff")
	h.script(read[0], read[1], okAt(shotsRequest, object{}), okAt(imageUpload, object{"image": second}), okAt(discardRequest, nil))
	h.failure(4, "HASH_MISMATCH", "validate")
	var seen []string
	h.serve(func(c call) reply {
		seen = append(seen, c.key)
		switch c.key {
		case openRequest:
			return ack(editOK)
		case listingsRequest:
			return ack(existingListing)
		case shotsRequest:
			putFile(t, "first.png", b)
			return ack(object{})
		case discardRequest:
			return ack(object{})
		default:
			t.Fatal("changed file reached upload")
			return ack(nil)
		}
	})
	h.failure(4, "HASH_MISMATCH", "validate")
	match(t, seen, []string{openRequest, listingsRequest, shotsRequest, discardRequest})
}

func TestReleaseAndDebugFiles(t *testing.T) {
	h := newHarness(t)
	build := h.fixture("test.aab")
	putFile(t, "mapping.txt", []byte("# compiler: R8\ncom.walk.A -> a:\n"))
	putFile(t, "symbols.zip", zipData(t, map[string][]byte{"arm64/libwalk.so.dbg": []byte("symbols")}))
	input := manifestJSON(t, object{
		"release":  object{"artifact": build, "status": "draft", "track": "Friends", "mapping": "mapping.txt", "nativeSymbols": "symbols.zip", "releaseNotes": object{"en-US": "Hello"}},
		"testing":  object{"Friends": object{"createClosedTrack": true, "googleGroups": []string{"Studio@example.org"}}},
		"details":  object{"contactEmail": "team@example.org"},
		"listings": object{"en-US": object{"title": "Walk", "shortDescription": "Go", "fullDescription": "Take a walk."}},
	})
	putFile(t, "gpcli.json", []byte(input))
	uploaded := object{"sha256": hashBytes(readBytes(t, build)), "versionCode": 2345}
	debugPath := "POST /upload" + editPath + "/apks/" + fixtureVersion + "/deobfuscationFiles/"
	created := h.script(
		okAt(openRequest, editOK), exchange{"GET " + editPath + "/tracks/Friends", failed(404, "notFound")},
		okAt(listingsRequest, existingListing), okAt("GET "+editPath+"/details", object{"contactWebsite": "https://example.org"}),
		okAt("GET "+editPath+"/bundles", object{}),
		okAt("POST "+editPath+"/tracks", object{}), okAt("PUT "+editPath+"/testers/Friends", object{}),
		okAt("PUT "+editPath+"/listings/en-US", object{}), okAt("PATCH "+editPath+"/details", object{}),
		okAt("POST /upload"+editPath+"/bundles", uploaded),
		okAt(debugPath+"proguard", object{"deobfuscationFile": object{"symbolType": "proguard"}}),
		okAt(debugPath+"nativeCode", object{"deobfuscationFile": object{"symbolType": "nativeCode"}}),
		okAt("PUT "+editPath+"/tracks/Friends", object{}), okAt(validationRequest, editOK), okAt(commitRequest, editOK),
	)
	result := h.ok("publish", "--confirm", testPackage)
	match(t, result["state"], "committed")
	calls := *created
	match(t, calls[5].body, object{"track": "Friends", "type": "CLOSED_TESTING", "formFactor": "DEFAULT"})
	match(t, calls[6].body["googleGroups"], []any{"studio@example.org"})
	match(t, calls[7].body["title"], "Walk")
	match(t, calls[8].body, object{"contactEmail": "team@example.org"})
	match(t, calls[9].data, readBytes(t, build))
	match(t, calls[10].data, readBytes(t, "mapping.txt"))
	match(t, calls[11].data, readBytes(t, "symbols.zip"))
	match(t, rows(calls[12].body, "releases")[0]["versionCodes"], []any{fixtureVersion})
	h.script(
		okAt(openRequest, editOK), okAt("GET "+editPath+"/tracks/Friends", object{}),
		okAt("GET "+editPath+"/testers/Friends", calls[6].body), okAt(listingsRequest, object{"listings": []object{calls[7].body}}),
		okAt("GET "+editPath+"/details", calls[8].body), okAt("GET "+editPath+"/tracks/Friends", calls[12].body),
		okAt("GET "+editPath+"/bundles", object{"bundles": []object{uploaded}}), okAt(discardRequest, nil),
	)
	replay := h.ok("publish", "--confirm", testPackage)
	match(t, replay["state"], "unchanged")
	contains(t, doc(t, replay["warnings"]), "Existing build reused")
	putFile(t, "mapping.txt", []byte("secret non mapping data"))
	h.failure(2, "INVALID_INPUT", "plan")
	putFile(t, "mapping.txt", []byte("com.example.old -> a:\n"))
	putFile(t, "symbols.zip", zipData(t, map[string][]byte{"classes.dex": []byte{0}}))
	h.failure(2, "INVALID_INPUT", "plan")
}
