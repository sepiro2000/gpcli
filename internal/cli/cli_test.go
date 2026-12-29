package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const testPackage = "dev.gpcli.verification"
const testAppPath = api + "/" + testPackage
const fixtureVersion = "2345"
const token = "local-play-test-token"
const cloudToken = "local-cloud-test-token"

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

type harness struct {
	*testing.T
	app         App
	dir, root   string
	out, stderr bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{T: t, dir: t.TempDir(), root: root}
	h.app = App{
		Files: os.DirFS(root), Out: &h.out, ErrOut: &h.stderr,
		transport: testTransport(func(r *http.Request) (*http.Response, error) {
			t.Fatalf("unexpected network request %s %s", r.Method, r.URL)
			return nil, nil
		}),
		pause: func(context.Context, time.Duration) error { return nil },
	}
	t.Setenv("GPCLI_ACCESS_TOKEN", token)
	t.Setenv("GPCLI_CLOUD_ACCESS_TOKEN", cloudToken)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(h.dir, "not-credentials.json"))
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, h.dir)
	}
	t.Chdir(h.dir)
	return h
}

func (h *harness) fixture(file string) string { return filepath.Join(h.root, "test", "fixtures", file) }
func (h *harness) example(file string) string { return filepath.Join(h.root, "examples", file) }

func putFile(t *testing.T, file string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func doc(t *testing.T, value any) string {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func match(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func contains(t *testing.T, got string, fragments ...string) {
	t.Helper()
	for _, s := range fragments {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %q in %s", s, got)
		}
	}
}

func (h *harness) invoke(ctx context.Context, stdin string, terminal bool, args ...string) (int, string, string) {
	h.Helper()
	h.out.Reset()
	h.stderr.Reset()
	h.app.Terminal = terminal
	h.app.In = strings.NewReader(stdin)
	rc := h.app.Run(ctx, args)
	for _, secret := range []string{token, cloudToken, "secret-test-material", "private-session-id"} {
		if strings.Contains(h.out.String()+h.stderr.String(), secret) {
			h.Fatalf("unsafe output in %q", args)
		}
	}
	return rc, h.out.String(), h.stderr.String()
}

func (h *harness) run(stdin string, want int, args ...string) object {
	h.Helper()
	rc, stdout, stderr := h.invoke(h.Context(), stdin, false, args...)
	if rc != want || stderr != "" {
		h.Fatalf("gpcli %q returned %d, want %d\n%s\n%s", args, rc, want, stdout, stderr)
	}
	if !slices.Contains(args, "--pretty") && (strings.Count(stdout, "\n") != 1 || !strings.HasSuffix(stdout, "\n")) {
		h.Fatalf("not a single JSON line %q", stdout)
	}
	var env object
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		h.Fatal(err)
	}
	if env["schemaVersion"] != float64(1) || env["ok"] != (rc == 0) {
		h.Fatalf("invalid envelope %s", stdout)
	}
	key := "data"
	if rc != 0 {
		key = "error"
	}
	value := nested(env, key)
	if value == nil {
		h.Fatalf("no %s in %s", key, stdout)
	}
	return value
}

func (h *harness) ok(args ...string) object { h.Helper(); return h.run("", 0, args...) }
func (h *harness) failure(code int, want string, args ...string) object {
	h.Helper()
	got := h.run("", code, args...)
	if got["code"] != want {
		h.Fatalf("wanted %s, got %v", want, got)
	}
	return got
}

func manifestJSON(t *testing.T, fields object) string {
	t.Helper()
	fields["schemaVersion"] = 1
	fields["packageName"] = testPackage
	return doc(t, fields)
}

func TestHumanAndJSON(t *testing.T) {
	h := newHarness(t)
	_, text, stderr := h.invoke(t.Context(), "", true)
	match(t, stderr, "")
	contains(t, text, "Google Play Console", "gpcli plan", "--json")
	for key, s := range commands {
		if !strings.Contains(text, key) {
			t.Errorf("missing %s in help", key)
		}
		rc, usage, err := h.invoke(t.Context(), "", true, "help", key)
		if rc != 0 || err != "" {
			t.Fatal(key, err)
		}
		contains(t, usage, s.Example)
		for _, flag := range s.Flags {
			contains(t, usage, "--"+flag)
		}
	}
	for _, key := range []string{"sign", "capture"} {
		if _, ok := commands[key]; ok {
			t.Fatal("unexpected command", key)
		}
		h.failure(2, "USAGE", key)
	}
	rc, stdout, stderr := h.invoke(t.Context(), "", true, "--version", "--json")
	match(t, rc, 0)
	match(t, stderr, "")
	contains(t, stdout, `"ok":true`, Version)
	_, stdout, _ = h.invoke(t.Context(), "", false, "-v", "--text")
	match(t, stdout, "gpcli "+Version+"\n")
	rc, stdout, stderr = h.invoke(t.Context(), "", true, "status", "--wrong")
	match(t, rc, exitInput)
	match(t, stdout, "")
	contains(t, stderr, "USAGE")
	rc, stdout, stderr = h.invoke(t.Context(), "", true, "status", "--wrong", "--json")
	match(t, rc, exitInput)
	match(t, stderr, "")
	contains(t, stdout, `"code":"USAGE"`)
	_, stdout, _ = h.invoke(t.Context(), "", true, "plan", "--package", testPackage, "--language", "ko-KR", "--title", "노트\x1b[31m")
	contains(t, stdout, "Local preview", "노트", "--confirm", testPackage)
	if strings.Contains(stdout, "\x1b") {
		t.Error("unsafe terminal escape")
	}
	_, _, stderr = h.invoke(t.Context(), "", true, "plan", "--package", testPackage, "--language", "ko-KR", "--title", strings.Repeat("걷", 31))
	contains(t, stderr, "listings.ko-KR.title", "30 characters", "31")
	match(t, h.ok("--pretty", "version")["version"], Version)
	for _, k := range []string{"manifest", "brief"} {
		schema := h.ok("schema", k)
		match(t, schema["type"], "object")
		_, text, _ := h.invoke(t.Context(), "", true, "schema", k)
		if !json.Valid([]byte(text)) {
			t.Fatal("human schema was not standalone JSON")
		}
	}
	match(t, nested(h.ok("doctor"), "auth")["verified"], "not-checked")
	contains(t, str(h.ok("guide"), "markdown"), "gpcli")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rc, stdout, _ = h.invoke(ctx, "", false, "version")
	match(t, rc, exitInterrupted)
	contains(t, stdout, "INTERRUPTED")
}

func TestRejectAmbiguousArguments(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{
		{"unknown"}, {"plan", "--help=0"}, {"-unknown"}, {"--bad"}, {"plan", "-m", "--json"}, {"plan", "-m", ""}, {"publish", "--dry-run", "--confirm", testPackage},
		{"publish", "-m", "foo", "--artifact", "thing"}, {"plan", "--confirm", testPackage}, {"status", "-m", "foo", "--package", testPackage},
		{"init", "--metadata-only", "--status", "draft"}, {"init", "--version-code", "3", "--artifact", "thing"}, {"publish", "--confirm=x", "--confirm=y"},
		{"image", "--file", "a", "--file", "b", "--type", "icon"}, {"schema", "foo"}, {"help", "foo"}, {"plan", "extra"}, {"plan", "--prepare-images"},
		{"plan", "--package", testPackage, "--type", "icon", "--file", "a"}, {"plan", "--package", testPackage, "--language", "en-US", "--file", "a"},
		{"plan", "--package", testPackage, "--language", "en-US", "--type", "icon", "--file", "a", "--file", "b"},
		{"plan", "--package", testPackage, "--language", "en-US", "--title", "a", "--brief", "file"},
		{"plan", "--package", testPackage, "--language", "en-US"}, {"publish", "--package", testPackage, "--track", "production"},
		{"init", "--package", testPackage, "--metadata-only"}, {"plan", "--package", testPackage, "--title", "a"},
		{"plan", "--package", testPackage, "--language", "en-US", "--assets", "store", "--type", "phoneScreenshots", "--file", "foo"},
		{"help", "--text", "--json"}, {"help", "--pretty", "--text"}, {"status", "--version-code=01", "--track", "../qa", "--foo"},
	} {
		h.failure(2, "USAGE", args...)
	}
	for _, args := range [][]string{{"status", "--version-code=01"}, {"status", "--track", "../qa"}, {"status", "--package", "one"}} {
		h.failure(2, "INVALID_INPUT", args...)
	}
}

func TestPlanCompatibilityAndGuards(t *testing.T) {
	h := newHarness(t)
	for name, expected := range map[string]string{
		"store.json":   "99d3f7c3cdd2a0da054ed2da8b3bb5ebb5636f62a92f1c2f67aa51c396707cae",
		"rollout.json": "b6e7a9eef8c28a2ae38ee1de3c62122c9635f604ea657365eb623d69e37f2d52",
	} {
		path := h.example(name)
		p := h.ok("plan", "-m", path)
		match(t, p["planId"], expected)
		match(t, h.ok("publish", "--dry-run", "--manifest="+path, "--expect", expected), p)
		h.failure(4, "PLAN_CHANGED", "diff", "-m", path, "--expect", "old")
		h.failure(4, "CONFIRM_PACKAGE", "publish", "-m", path, "--confirm", testPackage)
	}
	for _, track := range []string{"production", "wear:production", "automotive:Production"} {
		h.failure(4, "PRODUCTION_GUARD", "publish", "--package", testPackage, "--track", track, "--version-code", "34", "--status", "completed", "--confirm", testPackage)
	}
	copy := h.ok("compose", "--brief", h.example("brief.json"))
	contains(t, str(nested(nested(copy, "listings"), "ko-KR"), "fullDescription"), "• 사진 일기 — ", "달력")
	result := h.ok("plan", "--artifact", h.fixture("test.aab"), "--brief", h.example("brief.json"), "--review", "defer")
	match(t, nested(nested(result, "release"), "body")["status"], "draft")
	match(t, nested(result, "release")["track"], "internal")
	match(t, result["review"], "defer")
	match(t, len(items(nested(nested(result, "release"), "body"), "releaseNotes")), 2)
	h.failure(2, "INVALID_INPUT", "plan", "--package", testPackage, "--brief", h.example("brief.json"))
	t.Setenv("GPCLI_ACCESS_TOKEN", "")
	h.failure(3, "AUTH_FAILED", "status", "--package", testPackage)
}
