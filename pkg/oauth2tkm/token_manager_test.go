package oauth2tkm

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewOAuth2TokenManager_DefaultAndCustomClient(t *testing.T) {
	tm := NewOAuth2TokenManager("id", "secret", "client_credentials")
	if tm == nil {
		t.Fatal("expected token manager")
	}
	if tm.client == nil {
		t.Fatal("expected default http client")
	}
	if tm.client.Timeout != defaultHTTPTimeout {
		t.Fatalf("unexpected default timeout: %v", tm.client.Timeout)
	}

	customClient := &http.Client{Timeout: 3 * time.Second}
	tm = NewOAuth2TokenManager("id", "secret", "client_credentials", customClient)
	if tm.client != customClient {
		t.Fatal("expected custom http client to be used")
	}
}

func TestTokenAccessHelpers(t *testing.T) {
	if !(TokenAccess{}).IsEmpty() {
		t.Fatal("expected zero token to be empty")
	}

	nonEmpty := TokenAccess{AccessToken: "abc"}
	if nonEmpty.IsEmpty() {
		t.Fatal("expected non-empty token")
	}

	expired := TokenAccess{LastAuthentication: time.Now().Add(-2 * time.Minute), ExpiresIn: 10}
	if !expired.isExpired() {
		t.Fatal("expected expired token")
	}

	fresh := TokenAccess{LastAuthentication: time.Now(), ExpiresIn: 120}
	if fresh.isExpired() {
		t.Fatal("expected fresh token")
	}
}

func TestBuildParamsIncludesOptional(t *testing.T) {
	tm := NewOAuth2TokenManager("id", "secret", "client_credentials")
	tm.WithOptionalParams(map[string]string{"audience": "api"})

	params := tm.buildParams("read")
	if got := params.Get("client_id"); got != "id" {
		t.Fatalf("unexpected client_id: %q", got)
	}
	if got := params.Get("client_secret"); got != "secret" {
		t.Fatalf("unexpected client_secret: %q", got)
	}
	if got := params.Get("grant_type"); got != "client_credentials" {
		t.Fatalf("unexpected grant_type: %q", got)
	}
	if got := params.Get("scope"); got != "read" {
		t.Fatalf("unexpected scope: %q", got)
	}
	if got := params.Get("audience"); got != "api" {
		t.Fatalf("unexpected audience: %q", got)
	}
}

func TestBuildAuthRequestGetAndPost(t *testing.T) {
	tm := NewOAuth2TokenManager("id", "secret", "client_credentials")
	tm.WithAuthenticationURL("https://example.com/oauth/token")
	tm.WithOptionalParams(map[string]string{"resource": "svc"})

	reqGet, err := tm.buildAuthRequest(context.Background(), "scope-a")
	if err != nil {
		t.Fatalf("build GET request: %v", err)
	}
	if reqGet.Method != http.MethodGet {
		t.Fatalf("expected GET, got %s", reqGet.Method)
	}
	if reqGet.Header.Get("Content-Type") != "" {
		t.Fatalf("did not expect content-type for GET")
	}
	q := reqGet.URL.Query()
	if q.Get("scope") != "scope-a" || q.Get("resource") != "svc" {
		t.Fatalf("unexpected query params: %s", reqGet.URL.RawQuery)
	}

	tm.SendAsPost()
	reqPost, err := tm.buildAuthRequest(context.Background(), "scope-b")
	if err != nil {
		t.Fatalf("build POST request: %v", err)
	}
	if reqPost.Method != http.MethodPost {
		t.Fatalf("expected POST, got %s", reqPost.Method)
	}
	if got := reqPost.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
		t.Fatalf("unexpected content-type: %q", got)
	}
	body, err := io.ReadAll(reqPost.Body)
	if err != nil {
		t.Fatalf("read post body: %v", err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatalf("parse body: %v", err)
	}
	if values.Get("scope") != "scope-b" || values.Get("resource") != "svc" {
		t.Fatalf("unexpected body params: %s", string(body))
	}
}

func TestBuildAuthRequestInvalidURL(t *testing.T) {
	tm := NewOAuth2TokenManager("id", "secret", "client_credentials")
	tm.WithAuthenticationURL("://bad-url")

	if _, err := tm.buildAuthRequest(context.Background(), "scope"); err == nil {
		t.Fatal("expected invalid URL error")
	}
}

func TestGetAccessTokenRejectsEmptyScope(t *testing.T) {
	tm := NewOAuth2TokenManager("id", "secret", "client_credentials")
	_, err := tm.getAccessToken(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty scope")
	}
}

func TestSetAuthorizationHeaderUsesCache(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet {
			t.Fatalf("expected GET auth call, got %s", r.Method)
		}
		if r.URL.Query().Get("scope") != "scope-a" {
			t.Fatalf("unexpected scope: %q", r.URL.Query().Get("scope"))
		}
		_, _ = w.Write([]byte(`{"access_token":"tok-1","token_type":"Bearer","expires_in":60}`))
	}))
	defer srv.Close()

	tm := NewOAuth2TokenManager("id", "secret", "client_credentials", srv.Client())
	tm.WithAuthenticationURL(srv.URL)

	req1 := httptest.NewRequest(http.MethodGet, "http://example.com", nil)
	if err := tm.SetAuthorizationHeader(context.Background(), req1, "scope-a"); err != nil {
		t.Fatalf("set authorization header (1): %v", err)
	}
	if got := req1.Header.Get("Authorization"); got != "Bearer tok-1" {
		t.Fatalf("unexpected authorization header: %q", got)
	}

	req2 := httptest.NewRequest(http.MethodGet, "http://example.com", nil)
	if err := tm.SetAuthorizationHeader(context.Background(), req2, "scope-a"); err != nil {
		t.Fatalf("set authorization header (2): %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 authentication call due cache hit, got %d", got)
	}
}

func TestAuthenticateReturnsErrorOnNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
	}))
	defer srv.Close()

	tm := NewOAuth2TokenManager("id", "secret", "client_credentials", srv.Client())
	tm.WithAuthenticationURL(srv.URL)

	err := tm.authenticate(context.Background(), "scope-a")
	if err == nil {
		t.Fatal("expected authentication error")
	}
	if !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDoRequestWithGzipResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, _ = gz.Write([]byte(`{"ok":true}`))
		_ = gz.Close()

		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	tm := NewOAuth2TokenManager("id", "secret", "client_credentials", srv.Client())
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}

	body, status, err := tm.doRequest(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("unexpected status: %d", status)
	}
	if got := string(body); got != `{"ok":true}` {
		t.Fatalf("unexpected body: %s", got)
	}
}

func TestDecompressResponseUnsupportedEncoding(t *testing.T) {
	resp := &http.Response{
		Header: http.Header{"Content-Encoding": []string{"zstd"}},
		Body:   io.NopCloser(strings.NewReader("payload")),
	}

	if _, err := decompressResponse(resp); err == nil {
		t.Fatal("expected unsupported encoding error")
	}
}
