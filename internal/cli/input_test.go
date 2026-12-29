package cli

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrictInputAndCopy(t *testing.T) {
	h := newHarness(t)
	for _, body := range []string{
		`{"private_key":"secret-test-material"`,
		`{"packageName":"one","packageName":"two"}`,
		`{"a":{"b":1,"\u0062":3}}`, `{}[]`, strings.Repeat("[", 70) + strings.Repeat("]", 70),
	} {
		match(t, h.run(body, 2, "plan", "-m", "-")["code"], "INVALID_JSON")
	}
	match(t, h.run("\xff", 2, "plan", "-m", "-")["code"], "ENCODING")
	h.run(strings.Repeat("x", int(2*mib+1)), 2, "plan", "-m", "-")
	h.app.InputTerminal = true
	h.failure(2, "INVALID_INPUT", "plan", "-m", "-")
	h.app.InputTerminal = false
	putFile(t, "dir/note.txt", []byte("\ufeff첫 줄\r\n둘째 줄\r\n"))
	input := manifestJSON(t, object{"listings": object{"ko-KR": object{
		"title": strings.Repeat("🌄", 30), "fullDescription": object{"file": "note.txt"},
	}}})
	putFile(t, "dir/cli.json", []byte(input))
	p := h.ok("plan", "-m", "dir/cli.json")
	match(t, nested(nested(p, "listings"), "ko-KR")["fullDescription"], "첫 줄\n둘째 줄")
	putFile(t, "dir/note.txt", []byte("new copy"))
	h.failure(4, "PLAN_CHANGED", "diff", "-m", "dir/cli.json", "--expect", str(p, "planId"))
	putFile(t, "dir/note.txt", []byte(`{"private_key":"secret-test-material"}`))
	h.failure(2, "INVALID_INPUT", "plan", "-m", "dir/cli.json")
	h.run(`{"schemaVersion":1,"packageName":"dev.gpcli.test","refresh_token":"secret-test-material"}`, 2, "plan", "-m", "-")
	title := strings.Repeat("걷", 30)
	desc := "한 줄\r\n두 줄"
	result := h.ok("plan", "--package", testPackage, "--language", "ko-KR", "--title", title, "--full-description", desc)
	match(t, nested(nested(result, "listings"), "ko-KR"), object{"title": title, "fullDescription": "한 줄\n두 줄"})
	if _, ok := result["release"]; ok {
		t.Fatal("metadata included a release")
	}
	args := []string{"plan", "--version-code", "4", "--package", testPackage, "--track", "production", "--language", "ko-KR", "--status", "inProgress", "--user-fraction", "0.05", "--release-notes", desc}
	body := nested(nested(h.ok(args...), "release"), "body")
	match(t, body["userFraction"], .05)
	match(t, rows(body, "releaseNotes"), []object{{"language": "ko-KR", "text": "한 줄\n두 줄"}})
}

func TestManifestValidation(t *testing.T) {
	h := newHarness(t)
	for _, suffix := range []string{
		`"listings":{}`, `"testing":{}`, `"details":{}`,
		`"details":{"contactEmail":"bad"}`, `"details":{"contactWebsite":"file:///tmp/foo"}`,
		`"details":{"contactWebsite":"https://user:password@example.com"}`,
		`"listings":{"bad_lang":{"title":"app"}}`, `"listings":{"ko-KR":{"description":"typo"}}`,
		`"listings":{"ko-KR":{"title":"first\nsecond"}}`, `"listings":{"ko-KR":{"video":"https://youtube.com.evil.example/"}}`,
		`"listings":{"ko-KR":{"images":{"phoneScreenshots":[]}}}`,
		`"testing":{"production":{"googleGroups":["one@example.com"]}}`,
		`"testing":{"alpha":{"createClosedTrack":true}}`,
		`"testing":{"foo:custom":{"createClosedTrack":true}}`,
		`"testing":{"custom":{"googleGroups":["one@example.com","ONE@example.com"]}}`,
		`"review":"submit"`,
	} {
		input := `{"schemaVersion":1,"packageName":"com.example.app",` + suffix + "}"
		h.run(input, exitInput, "plan", "-m", "-")
	}
	for _, edit := range []object{
		{"track": "../production"}, {"versionCodes": []any{"01"}}, {"versionCodes": []any{1, "1"}}, {"versionCodes": []any{2100000001}},
		{"status": "inProgress"}, {"userFraction": .3}, {"status": "inProgress", "userFraction": 1},
		{"artifact": "extra.aab"}, {"mapping": "mapping.txt"}, {"versionCodes": nil}, {"inAppUpdatePriority": 6}, {"name": "release\n"},
		{"countryTargeting": object{"countries": []string{"KR"}}},
		{"countryTargeting": object{"countries": []string{"KR", "KR"}}, "status": "inProgress", "userFraction": .2},
		{"status": "inProgress", "userFraction": .2, "track": "internal", "countryTargeting": object{"countries": []string{"KR"}}},
	} {
		release := object{"status": "completed", "track": "production", "versionCodes": []int{1}}
		for k, v := range edit {
			release[k] = v
		}
		h.run(manifestJSON(t, object{"release": release}), 2, "plan", "-m", "-")
	}
	h.run(`{"ko-KR":{"title":"A","summary":"B","features":[""]}}`, 2, "compose", "--brief", "-")
	h.run(`{"ko-KR":{"title":"A","summary":"B","features":["a\nb"]}}`, 2, "compose", "--brief", "-")
	h.run(`{"ko-KR":{"title":"A","summary":"B","features":["a"],"changes":["a\nb"]}}`, 2, "compose", "--brief", "-")
}

func TestInitAndDiscoveryIsolation(t *testing.T) {
	h := newHarness(t)
	putFile(t, "app/build/outputs/bundle/release/app-release.aab", readBytes(t, h.fixture("test.aab")))
	putFile(t, "app/build/outputs/apk/release/app-release.apk", readBytes(t, h.fixture("test.apk")))
	putFile(t, "app/build/outputs/app-unsigned-release.aab", []byte("skip"))
	putFile(t, "app/build/outputs/app-debug-release.aab", []byte("skip"))
	putFile(t, "gpcli.json", []byte("invalid default input"))
	p := h.ok("plan", "--package", testPackage, "--contact-email", "support@example.com")
	if p["release"] != nil {
		t.Fatal("direct input discovered a release")
	}
	if err := os.Mkdir("publish", 0700); err != nil {
		t.Fatal(err)
	}
	init := h.ok("init", "-m", "publish/test.json", "--brief", h.example("brief.json"))
	manifest := nested(init, "manifest")
	match(t, nested(manifest, "release")["artifact"], "../app/build/outputs/bundle/release/app-release.aab")
	match(t, h.ok("plan", "-m", "publish/test.json")["packageName"], testPackage)
	h.failure(4, "FILE_EXISTS", "init", "-m", "publish/test.json")
	h.failure(4, "FILE_EXISTS", "init")
	match(t, string(readBytes(t, "gpcli.json")), "invalid default input")
	putFile(t, "app/build/outputs/blue-release.aab", readBytes(t, h.fixture("test.aab")))
	h.failure(4, "AMBIGUOUS_BUILD", "init", "-m", "-")
	meta := h.ok("init", "-m", "-", "--metadata-only", "--package", testPackage, "--contact-email", "a@example.com")
	if nested(meta, "manifest")["release"] != nil || meta["file"] != nil {
		t.Fatal(meta)
	}
	rc, out, _ := h.invoke(t.Context(), "", true, "init", "--metadata-only", "-m", "-", "--package", testPackage, "--language", "en-US", "--title", "Walk")
	match(t, rc, 0)
	if !json.Valid([]byte(out)) {
		t.Fatal(out)
	}
	h.run(out, 0, "plan", "-m", "-")
	h.ok("init", "--version-code", "1", "--package", testPackage, "-m", "-")
}

func zipData(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, k := range sorted(entries) {
		part, err := w.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(entries[k]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func zipEntry(t *testing.T, file, name string) []byte {
	t.Helper()
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	f, err := z.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExistingBuildsOnly(t *testing.T) {
	h := newHarness(t)
	t.Setenv("PATH", "")
	for kind, marker := range map[string]string{"aab": "jar", "apk": "apkSigningBlock"} {
		file := h.fixture("test." + kind)
		info := h.ok("artifact", "--artifact", file)
		match(t, info["packageName"], testPackage)
		match(t, info["versionCode"], fixtureVersion)
		match(t, info["versionName"], "2.3.45")
		match(t, info["targetSdk"], "35")
		match(t, info["debuggable"], false)
		match(t, info["signingMarker"], marker)
		match(t, info["permissions"], []any{"android.permission.INTERNET"})
		match(t, info["sha256"], hashBytes(readBytes(t, file)))
		h.failure(exitInput, "PACKAGE_MISMATCH", "plan", "--artifact", file, "--package", "other.name")
		path := "AndroidManifest.xml"
		entries := map[string][]byte{}
		if kind == "aab" {
			path = "base/manifest/" + path
			entries["BundleConfig.pb"] = []byte{1}
		}
		entries[path] = zipEntry(t, file, path)
		unsigned := filepath.Join(h.dir, "unsigned."+kind)
		putFile(t, unsigned, zipData(t, entries))
		match(t, h.ok("artifact", "--artifact", unsigned)["signingMarker"], nil)
		h.failure(2, "INVALID_INPUT", "plan", "--artifact", unsigned)
		match(t, h.ok("share", "--dry-run", "--artifact", unsigned)["state"], "previewed")
		entries[path] = []byte("invalid")
		putFile(t, unsigned, zipData(t, entries))
		h.failure(2, "INVALID_ARTIFACT", "artifact", "--artifact", unsigned)
	}
	putFile(t, "bad.apk", []byte("not a zip file"))
	h.failure(2, "INVALID_ARTIFACT", "artifact", "--artifact", "bad.apk")
	h.failure(2, "INVALID_INPUT", "artifact", "--artifact", "app.jar")
	h.failure(2, "FILE_ERROR", "artifact", "--artifact", "missing.apk")
	putFile(t, "bad.aab", zipData(t, map[string][]byte{"file": []byte{1}}))
	h.failure(2, "INVALID_INPUT", "artifact", "--artifact", "bad.aab")
}
