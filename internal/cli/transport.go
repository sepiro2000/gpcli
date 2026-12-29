package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const (
	origin     = "https://androidpublisher.googleapis.com"
	api        = "/androidpublisher/v3/applications"
	playScope  = "https://www.googleapis.com/auth/androidpublisher"
	cloudScope = "https://www.googleapis.com/auth/cloud-platform"
)

var (
	playPath       = regexp.MustCompile(`^/(?:resumable/)?(?:upload/)?androidpublisher/v3/`)
	googleHosts    = []string{"androidpublisher.googleapis.com", "www.googleapis.com", "content-androidpublisher.googleapis.com"}
	cloudHosts     = []string{"cloudresourcemanager.googleapis.com", "iam.googleapis.com", "serviceusage.googleapis.com"}
	tokenValue     = regexp.MustCompile(`^[!-~]+$`)
	billingProject = regexp.MustCompile(`^[a-zA-Z0-9_.:-]+$`)
)

type client struct {
	ctx     context.Context
	http    *http.Client
	pause   func(context.Context, time.Duration) error
	cloud   bool
	source  oauth2.TokenSource
	project string
}

func (a *App) client(ctx context.Context, cloud bool) *client {
	hc := &http.Client{
		Transport:     a.transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	wait := a.pause
	if wait == nil {
		wait = delay
	}
	return &client{ctx: ctx, http: hc, pause: wait, cloud: cloud}
}

func delay(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return interrupted()
	case <-time.After(d):
		return nil
	}
}

func (c *client) backoff(attempt int) error {
	return c.pause(c.ctx, time.Second<<attempt+time.Duration(rand.IntN(500))*time.Millisecond)
}

func credentialSource() string {
	if os.Getenv("GPCLI_ACCESS_TOKEN") != "" {
		return "GPCLI_ACCESS_TOKEN"
	}
	if os.Getenv("GOOGLE_APPLICATION_CREDENTIALS") != "" {
		return "GOOGLE_APPLICATION_CREDENTIALS"
	}
	return "application-default"
}

func (c *client) credentials() (string, error) {
	supplied, scope := os.Getenv("GPCLI_ACCESS_TOKEN"), playScope
	failed := failure(exitAuth, "AUTH_FAILED", "Unable to obtain Google credentials.", "Set up trusted Application Default Credentials or supply GPCLI_ACCESS_TOKEN with the androidpublisher scope.").with("source", credentialSource())
	if c.cloud {
		supplied, scope = os.Getenv("GPCLI_CLOUD_ACCESS_TOKEN"), cloudScope
		failed = failure(exitAuth, "CLOUD_AUTH_FAILED", "Could not obtain Cloud setup credentials.", "Provide authorized ADC or GPCLI_CLOUD_ACCESS_TOKEN for cloud-platform.")
	}
	if supplied != "" {
		if !tokenValue.MatchString(supplied) {
			return "", failed
		}
		return supplied, nil
	}
	if c.source == nil {
		// ADC is selected exclusively by the local environment. The manifest
		// cannot supply credentials, a token URL, or an executable provider.
		hc := *c.http
		hc.Timeout = 45 * time.Second
		ctx := context.WithValue(c.ctx, oauth2.HTTPClient, &hc)
		creds, err := google.FindDefaultCredentials(ctx, scope)
		if err != nil {
			return "", failed
		}
		c.source = creds.TokenSource
		var quota struct {
			ID string `json:"quota_project_id"`
		}
		_ = json.Unmarshal(creds.JSON, &quota)
		c.project = valueOr(os.Getenv("GOOGLE_CLOUD_QUOTA_PROJECT"), quota.ID)
		if !billingProject.MatchString(c.project) {
			c.project = ""
		}
	}
	token, err := c.source.Token()
	if err != nil || token == nil || !tokenValue.MatchString(token.AccessToken) {
		if c.ctx.Err() != nil {
			return "", interrupted()
		}
		return "", failed
	}
	return token.AccessToken, nil
}

func (c *client) destination(target string) (*url.URL, error) {
	if strings.HasPrefix(target, "/") {
		target = origin + target
	}
	u, err := url.Parse(target)
	bad := failure(exitAPI, "UNTRUSTED_ENDPOINT", "Unexpected Google API destination.", "")
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || strings.Contains(u.Path, "\\") {
		return nil, bad
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return nil, bad
		}
	}
	if c.cloud {
		if !slices.Contains(cloudHosts, u.Host) || !strings.HasPrefix(u.Path, "/v1/") {
			return nil, bad
		}
	} else if !slices.Contains(googleHosts, u.Host) || !playPath.MatchString(u.Path) {
		return nil, bad
	}
	return u, nil
}

type request struct {
	method, target, operation string
	body                      []byte
	headers                   http.Header
	resumable                 bool
}

type response struct {
	data    object
	headers http.Header
	status  int
}

func (c *client) call(method, target string, body any) (object, error) {
	r := request{method: method, target: target}
	if body != nil {
		b, err := encode(body, false)
		if err != nil {
			return nil, err
		}
		r.body = bytes.TrimSpace(b)
		r.headers = http.Header{"Content-Type": {"application/json; charset=utf-8"}}
	}
	result, err := c.request(r)
	return result.data, err
}

func (c *client) get(path string) (object, error) { return c.call("GET", path, nil) }

func (c *client) request(r request) (response, error) {
	u, err := c.destination(r.target)
	if err != nil {
		return response{}, err
	}
	if r.operation == "" {
		r.operation = r.method + " " + u.EscapedPath()
	}
	for attempts := 0; ; attempts++ {
		if c.ctx.Err() != nil {
			return response{}, interrupted()
		}
		token, err := c.credentials()
		if err != nil {
			return response{}, err
		}
		res, err := c.send(r, u, token)
		if err == nil || r.method != "GET" || attempts >= 3 || asFailure(err).exit != exitTransient {
			return res, err
		}
		if err = c.backoff(attempts); err != nil {
			return response{}, err
		}
	}
}

func (c *client) send(r request, u *url.URL, token string) (response, error) {
	var out response
	timeout := 5 * time.Minute
	if r.method == "GET" {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(c.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, r.method, u.String(), bytes.NewReader(r.body))
	if err != nil {
		return out, unexpected("Could not construct the Google API request.")
	}
	if r.headers != nil {
		req.Header = r.headers.Clone()
	}
	req.Header.Set("User-Agent", "gpcli/"+Version)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if c.project != "" {
		req.Header.Set("X-Goog-User-Project", c.project)
	}
	network := func() error {
		if c.ctx.Err() != nil {
			return interrupted()
		}
		return failure(exitTransient, "NETWORK", "Google API network error or timeout.", "Check network connectivity and retry.").with("operation", r.operation)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return out, network()
	}
	defer resp.Body.Close()
	out = response{data: object{}, headers: resp.Header, status: resp.StatusCode}
	const maxBody = 32 * mib
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return out, network()
	}
	if r.resumable && resp.StatusCode == 308 {
		return out, nil
	}
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	if len(data) > 0 && (int64(len(data)) > maxBody || !utf8.Valid(data) || json.Unmarshal(data, &out.data) != nil || out.data == nil) {
		if ok {
			return out, unexpected("Google API returned invalid JSON.").with("operation", r.operation)
		}
		out.data = nil
	}
	if !ok {
		return out, apiError(resp.StatusCode, out.data, r.operation, c.cloud, token)
	}
	return out, nil
}
