package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestADCExchangesAndReusesScopedCredentials(t *testing.T) {
	h := newHarness(t)
	t.Setenv("GPCLI_ACCESS_TOKEN", "")
	t.Setenv("GPCLI_CLOUD_ACCESS_TOKEN", "")
	t.Setenv("GOOGLE_CLOUD_QUOTA_PROJECT", "")
	file := filepath.Join(h.dir, "adc.json")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", file)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	data, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: data})
	putFile(t, file, []byte(doc(t, object{"type": "service_account", "client_email": serviceEmail, "private_key": string(pemData), "project_id": "my-project", "quota_project_id": "test-quota", "token_uri": "https://oauth2.googleapis.com/token"})))
	var scopes []string
	var uses int
	h.app.transport = testTransport(func(r *http.Request) (*http.Response, error) {
		reply := object{}
		if r.URL.Host == "oauth2.googleapis.com" {
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			parts := strings.Split(r.Form.Get("assertion"), ".")
			if len(parts) != 3 {
				t.Fatal("expected a JWT")
			}
			payload, err := base64.RawURLEncoding.DecodeString(parts[1])
			if err != nil {
				t.Fatal(err)
			}
			var claims object
			if err = json.Unmarshal(payload, &claims); err != nil {
				t.Fatal(err)
			}
			scopes = append(scopes, str(claims, "scope"))
			match(t, claims["iss"], serviceEmail)
			reply = object{"access_token": "issued-token", "token_type": "Bearer", "expires_in": 3600}
		} else {
			match(t, r.URL.Host, "androidpublisher.googleapis.com")
			match(t, r.Header.Get("Authorization"), "Bearer issued-token")
			match(t, r.Header.Get("X-Goog-User-Project"), "test-quota")
			uses++
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(doc(t, reply)))}, nil
	})
	c := h.app.client(t.Context(), false)
	if _, err = c.credentials(); err != nil {
		t.Fatal(err)
	}
	if _, err = c.get(testAppPath + "/tracks/internal/releases"); err != nil {
		t.Fatal(err)
	}
	if _, err = h.app.client(t.Context(), true).credentials(); err != nil {
		t.Fatal(err)
	}
	match(t, uses, 1)
	match(t, scopes, []string{playScope, cloudScope})
	match(t, credentialSource(), "GOOGLE_APPLICATION_CREDENTIALS")
}

func TestEndpointIsolationAndRedaction(t *testing.T) {
	h := newHarness(t)
	c := h.app.client(t.Context(), false)
	for _, url := range []string{
		"http://androidpublisher.googleapis.com" + testAppPath, "https://token@androidpublisher.googleapis.com" + testAppPath,
		origin + ":443" + testAppPath, origin + "/v1/projects/x", origin + api + "/../bad", origin + api + "/%2e%2e/unsafe", origin + api + "#fragment",
		"https://androidpublisher.googleapis.com.invalid/" + api, "https://iam.googleapis.com/v1/projects/name",
	} {
		_, err := c.get(url)
		if err == nil || asFailure(err).Code != "UNTRUSTED_ENDPOINT" {
			t.Fatalf("accepted %s", url)
		}
	}
	if _, err := h.app.client(t.Context(), true).get(api); err == nil {
		t.Fatal("cloud client accepted Play destination")
	}
	unsafe := "Bearer " + token + "?upload_id=private-session-id and -----BEGIN PRIVATE KEY-----secret-test-material-----END PRIVATE KEY-----"
	path := "GET " + testAppPath + "/tracks/production/releases"
	h.script(exchange{path, respond(403, object{"error": object{"message": unsafe, "errors": []object{{"reason": token}}}})},
		exchange{path, reply{status: 302, headers: http.Header{"Location": {"https://example.org"}}}},
		exchange{path, reply{status: 200, body: []byte("bad response secret-test-material")}},
	)
	h.failure(3, "ACCESS_DENIED", "status", "--package", testPackage)
	h.failure(5, "PLAY_REJECTED", "status", "--package", testPackage)
	h.failure(5, "INVALID_RESPONSE", "status", "--package", testPackage)
	t.Setenv("GPCLI_ACCESS_TOKEN", "bad token")
	h.failure(3, "AUTH_FAILED", "doctor", "--online")
}

func TestReadRetriesButWritesDoNot(t *testing.T) {
	h := newHarness(t)
	path := "GET " + testAppPath + "/tracks/production/releases"
	h.script(exchange{path, failed(429, "busy")}, exchange{path, failed(503, "busy")}, exchange{path, reply{err: errors.New("secret-test-material")}}, okAt(path, object{}))
	h.ok("status", "--package", testPackage)
	retry := exchange{path, failed(503, "busy")}
	h.script(retry, retry, retry, retry)
	h.failure(6, "SERVICE_UNAVAILABLE", "status", "--package", testPackage)
	h.script(exchange{openRequest, failed(503, "busy")})
	h.failure(6, "SERVICE_UNAVAILABLE", "inspect", "--package", testPackage)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if delay(ctx, 1<<50) == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestResumableUploadAcknowledgedOffsets(t *testing.T) {
	h := newHarness(t)
	data := bytes.Repeat([]byte("0123456789abcdef"), int(chunkSize/16)+39)
	putFile(t, "large.aab", data)
	info, err := fingerprint(".", "large.aab", 50<<30, octets)
	if err != nil {
		t.Fatal(err)
	}
	path := editPath + "/bundles"
	upload := "/upload" + path
	session := origin + upload + "?upload_id=private-session-id"
	init := reply{status: 200, headers: http.Header{"Location": {session}}}
	calls := h.script(
		exchange{"POST " + upload, init},
		exchange{"PUT " + upload, reply{err: errors.New("private-session-id")}},
		exchange{"PUT " + upload, failed(503, "down")},
		exchange{"PUT " + upload, reply{status: 308, headers: http.Header{"Range": {"bytes=0-41"}}}},
		exchange{"PUT " + upload, reply{status: 308, headers: http.Header{"Range": {fmt.Sprint("0-", chunkSize-1)}}}},
		exchange{"PUT " + upload, failed(503, "timeout")},
		okAt("PUT "+upload, object{"versionCode": 2345, "sha256": info.SHA}),
	)
	c := h.app.client(t.Context(), false)
	result, err := c.uploadFile(path, ".", info)
	if err != nil {
		t.Fatal(err)
	}
	match(t, result["sha256"], info.SHA)
	ranges := []string{
		fmt.Sprintf("bytes 0-%d/%d", chunkSize-1, info.Size),
		fmt.Sprintf("bytes */%d", info.Size), fmt.Sprintf("bytes */%d", info.Size),
		fmt.Sprintf("bytes 42-%d/%d", chunkSize+41, info.Size),
		fmt.Sprintf("bytes %d-%d/%d", chunkSize, info.Size-1, info.Size),
		fmt.Sprintf("bytes */%d", info.Size),
	}
	for i, call := range (*calls)[1:] {
		match(t, call.headers.Get("Content-Range"), ranges[i])
		if strings.Contains(ranges[i], "*") {
			match(t, len(call.data), 0)
		}
	}
	if !bytes.Equal((*calls)[4].data, data[42:chunkSize+42]) || !bytes.Equal((*calls)[5].data, data[chunkSize:]) {
		t.Fatal("resumed with wrong bytes")
	}
	h.script(exchange{"POST " + upload, reply{status: 200, headers: http.Header{"Location": {"https://example.org/bad?upload_id=private-session-id"}}}})
	c = h.app.client(t.Context(), false)
	_, err = c.uploadFile(path, ".", info)
	match(t, asFailure(err).Code, "UNTRUSTED_ENDPOINT")
}

func TestResumableFailuresCannotComplete(t *testing.T) {
	h := newHarness(t)
	c := h.app.client(t.Context(), false)
	session := origin + "/upload" + editPath + "/bundles?upload_id=private-session-id"
	req := "PUT /upload" + editPath + "/bundles"
	data := []byte("few bytes")
	info := FileInfo{"x", int64(len(data)), hashBytes(data), octets}
	for _, r := range []string{"garbage", "bytes=1-3", "bytes=0-8", "bytes=0-50", "0-999999999999999999999"} {
		h.script(exchange{req, reply{status: 308, headers: http.Header{"Range": {r}}}})
		c = h.app.client(t.Context(), false)
		_, err := c.resume(session, info, bytes.NewReader(data))
		match(t, asFailure(err).Code, "INVALID_RESPONSE")
	}
	stuck := exchange{req, respond(308, nil)}
	h.script(stuck, stuck, stuck, stuck, stuck)
	c = h.app.client(t.Context(), false)
	_, err := c.resume(session, info, bytes.NewReader(data))
	match(t, asFailure(err).Code, "UPLOAD_STALLED")
	_, err = c.resume(session, info, bytes.NewReader([]byte("bad bytes")))
	match(t, asFailure(err).Code, "HASH_MISMATCH")
	_, err = c.resume(session, info, strings.NewReader("x"))
	match(t, asFailure(err).exit, exitInput)
}
