package oauth2tkm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// OAuth2TokenManager manages the lifecycle and caching of OAuth2 access tokens.
type OAuth2TokenManager struct {
	mu           sync.RWMutex
	cache        map[string]TokenAccess
	authParams   map[string]string
	client       *http.Client
	authURL      string
	clientID     string
	clientSecret string
	grantType    string
	sendAsPost   bool
}

// NewOAuth2TokenManager creates a new OAuth2TokenManager.
// An optional *http.Client may be provided; when omitted a default client
// with a 20-second timeout is used.
func NewOAuth2TokenManager(
	clientID,
	clientSecret,
	grantType string,
	client ...*http.Client,
) *OAuth2TokenManager {
	tm := &OAuth2TokenManager{
		clientID:     clientID,
		clientSecret: clientSecret,
		grantType:    grantType,
		client:       &http.Client{Timeout: defaultHTTPTimeout},
		cache:        make(map[string]TokenAccess),
		authParams:   make(map[string]string),
	}

	if len(client) > 0 && client[0] != nil {
		tm.client = client[0]
	}

	return tm
}

// WithAuthenticationURL sets the OAuth2 token endpoint URL.
func (tm *OAuth2TokenManager) WithAuthenticationURL(u string) { tm.authURL = u }

// WithOptionalParams attaches extra query/body parameters to every
// authentication request (e.g. "audience", "resource").
func (tm *OAuth2TokenManager) WithOptionalParams(params map[string]string) { tm.authParams = params }

// SendAsGet configures the manager to send authentication requests via GET
// with parameters encoded in the query string (default behaviour).
func (tm *OAuth2TokenManager) SendAsGet() { tm.sendAsPost = false }

// SendAsPost configures the manager to send authentication requests via POST
// with parameters encoded in the request body as application/x-www-form-urlencoded.
func (tm *OAuth2TokenManager) SendAsPost() { tm.sendAsPost = true }

// SetAuthorizationHeader retrieves a valid token for scope and injects it into
// r as an "Authorization: <token_type> <access_token>" header.
func (tm *OAuth2TokenManager) SetAuthorizationHeader(ctx context.Context, r *http.Request, scope string) error {
	token, err := tm.getAccessToken(ctx, scope)
	if err != nil {
		return err
	}

	r.Header.Set("Authorization", token.TokenType+" "+token.AccessToken)
	return nil
}

// getAccessToken returns a valid token for the given scope.
// It serves the token from cache when it is still valid, otherwise it
// re-authenticates and returns the freshly issued token.
func (tm *OAuth2TokenManager) getAccessToken(ctx context.Context, scope string) (TokenAccess, error) {
	if scope == "" {
		return TokenAccess{}, fmt.Errorf("access scope must not be empty")
	}

	cached := tm.cachedToken(scope)
	if !cached.IsEmpty() && !cached.isExpired() {
		return cached, nil
	}

	if err := tm.authenticate(ctx, scope); err != nil {
		return TokenAccess{}, err
	}

	return tm.cachedToken(scope), nil
}

// cachedToken performs a thread-safe read of the token cache for scope.
// Returns an empty TokenAccess when the scope is not present.
func (tm *OAuth2TokenManager) cachedToken(scope string) TokenAccess {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.cache[scope]
}

// storeToken performs a thread-safe write of token into the cache for scope.
func (tm *OAuth2TokenManager) storeToken(scope string, token TokenAccess) {
	token.LastAuthentication = time.Now().Add(-tokenExpiryGraceSec)

	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.cache[scope] = token
}

// authenticate requests a new token from the OAuth2 endpoint for scope and
// stores the result in the cache. It is the caller's responsibility to read
// the token back from cache after a successful call.
func (tm *OAuth2TokenManager) authenticate(ctx context.Context, scope string) error {
	req, err := tm.buildAuthRequest(ctx, scope)
	if err != nil {
		return err
	}

	body, statusCode, err := tm.doRequest(req)
	if err != nil {
		return err
	}

	if statusCode != http.StatusOK {
		return fmt.Errorf("authentication failed with status %d", statusCode)
	}

	var token TokenAccess
	if err := json.Unmarshal(body, &token); err != nil {
		return fmt.Errorf("decoding token response: %w", err)
	}

	tm.storeToken(scope, token)
	return nil
}

// buildAuthRequest constructs the HTTP request for the token endpoint,
// encoding parameters as query string (GET) or request body (POST).
func (tm *OAuth2TokenManager) buildAuthRequest(ctx context.Context, scope string) (*http.Request, error) {
	u, err := url.Parse(tm.authURL)
	if err != nil {
		return nil, fmt.Errorf("invalid authentication URL: %w", err)
	}

	params := tm.buildParams(scope)

	method := http.MethodGet
	var body io.Reader

	if tm.sendAsPost {
		method = http.MethodPost
		body = bytes.NewBufferString(params.Encode())
		u.RawQuery = ""
	} else {
		u.RawQuery = params.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("creating authentication request: %w", err)
	}

	req.Header.Set("Accept", "application/json; charset=utf-8")
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	if tm.sendAsPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	return req, nil
}

// buildParams assembles the full set of query/body parameters for an
// authentication request, merging the required OAuth2 fields with any
// optional parameters registered via WithOptionalParams.
func (tm *OAuth2TokenManager) buildParams(scope string) url.Values {
	q := url.Values{}
	q.Set("client_id", tm.clientID)
	q.Set("client_secret", tm.clientSecret)
	q.Set("grant_type", tm.grantType)
	q.Set("scope", scope)

	for k, v := range tm.authParams {
		q.Set(k, v)
	}
	return q
}

// doRequest executes req, decompresses the response body, and returns the raw
// bytes alongside the HTTP status code. The response body is always drained
// and closed before returning.
func (tm *OAuth2TokenManager) doRequest(req *http.Request) ([]byte, int, error) {
	resp, err := tm.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("sending authentication request: %w", err)
	}
	defer resp.Body.Close()

	reader, err := decompressResponse(resp)
	if err != nil {
		return nil, 0, fmt.Errorf("decompressing response: %w", err)
	}

	body, err := io.ReadAll(reader)
	if err != nil {
		return nil, 0, fmt.Errorf("reading response body: %w", err)
	}

	return body, resp.StatusCode, nil
}
