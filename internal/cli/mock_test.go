package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const editBase = testAppPath + "/edits"
const editPath = editBase + "/edit-1"
const openRequest = "POST " + editBase
const discardRequest = "DELETE " + editPath
const validationRequest = "POST " + editPath + ":validate"
const commitRequest = "POST " + editPath + ":commit"

var editOK = object{"id": "edit-1"}

type call struct {
	method, path, host, key string
	headers                 http.Header
	query                   url.Values
	body                    object
	data                    []byte
}

type reply struct {
	status  int
	body    any
	headers http.Header
	err     error
}

func respond(status int, body any) reply { return reply{status: status, body: body} }
func ack(body any) reply                 { return respond(200, body) }
func failed(status int, reason string) reply {
	return respond(status, object{"error": object{"message": "test failure", "details": []object{{"reason": reason}}}})
}

type responder func(call) reply

func (h *harness) serve(fn responder) {
	h.Helper()
	check := discoveryCheck(h.T)
	h.app.transport = testTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.User != nil {
			h.Fatalf("unexpected URL %s", r.URL)
		}
		c := call{method: r.Method, path: r.URL.Path, host: r.URL.Host, key: r.Method + " " + r.URL.Path, headers: r.Header.Clone(), query: r.URL.Query()}
		if r.Body != nil {
			defer r.Body.Close()
			var err error
			c.data, err = io.ReadAll(r.Body)
			if err != nil {
				h.Fatal(err)
			}
			if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				if err := json.Unmarshal(c.data, &c.body); err != nil {
					h.Fatal(err)
				}
			}
		}
		want := token
		if c.host != "androidpublisher.googleapis.com" {
			want = cloudToken
		}
		match(h.T, c.headers.Get("Authorization"), "Bearer "+want)
		match(h.T, c.headers.Get("User-Agent"), "gpcli/"+Version)
		if check != nil && c.host == "androidpublisher.googleapis.com" && c.query.Get("upload_id") == "" {
			check(c)
		}
		response := fn(c)
		if response.err != nil {
			return nil, response.err
		}
		var data []byte
		switch b := response.body.(type) {
		case nil:
		case []byte:
			data = b
		default:
			data = []byte(doc(h.T, b))
		}
		return &http.Response{StatusCode: response.status, Header: response.headers, Body: io.NopCloser(bytes.NewReader(data)), Request: r}, nil
	})
}

type exchange struct {
	key string
	res reply
}

func okAt(key string, body any) exchange { return exchange{key, ack(body)} }
func (h *harness) script(steps ...exchange) *[]call {
	h.Helper()
	var calls []call
	h.serve(func(c call) reply {
		i := len(calls)
		if i >= len(steps) {
			h.Fatalf("unexpected request %s after %d steps", c.key, i)
		}
		step := steps[i]
		if c.key != step.key {
			h.Fatalf("step %d got %q, want %q", i, c.key, step.key)
		}
		calls = append(calls, c)
		return step.res
	})
	h.Cleanup(func() {
		if len(calls) < len(steps) {
			h.Errorf("only %d of %d requests, expected %s", len(calls), len(steps), steps[len(calls)].key)
		}
	})
	return &calls
}

func TestReadOnlyOperations(t *testing.T) {
	h := newHarness(t)
	path := "GET " + testAppPath + "/tracks/"
	releases := object{"releases": []object{
		{"releaseName": "First", "releaseLifecycleState": "RELEASE_LIFECYCLE_STATE_AVAILABLE", "activeArtifacts": []object{{"versionCode": 123}}},
		{"releaseName": "Next", "releaseLifecycleState": "RELEASE_LIFECYCLE_STATE_IN_REVIEW", "activeArtifacts": []object{{"versionCode": 2345}}},
	}}
	h.script(
		exchange{path + "wear:internal/releases", failed(404, "NOT_FOUND")}, okAt(path+"wear:qa/releases", releases),
		okAt(path+"production/releases", releases), okAt(path+"production/releases", releases), okAt(path+"production/releases", releases),
	)
	result := h.ok("status", "--package", testPackage, "--track", "wear:internal", "--version-code", "2345")
	match(t, result["track"], "wear:qa")
	match(t, result["requestedTrack"], "wear:internal")
	match(t, result["found"], true)
	match(t, len(rows(result, "releases")), 1)
	absent := h.ok("status", "--package", testPackage, "--version-code", "999")
	match(t, absent["found"], false)
	match(t, absent["releases"], []any{})
	rc, out, _ := h.invoke(t.Context(), "", true, "status", "--package", testPackage)
	match(t, rc, 0)
	contains(t, out, "IN REVIEW", "2345", "First", "Next")
	match(t, nested(h.ok("doctor", "--online", "--package", testPackage), "auth")["verified"], "releases.list")
	match(t, nested(h.ok("doctor", "--online"), "auth")["verified"], "token-available")
}
