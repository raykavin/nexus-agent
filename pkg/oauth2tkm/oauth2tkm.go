package oauth2tkm

import "time"

const (
	defaultHTTPTimeout  = 20 * time.Second
	tokenExpiryGraceSec = 5 * time.Second
)

// TokenAccess holds an OAuth2 access token and its associated metadata.
type TokenAccess struct {
	AccessToken        string    `json:"access_token"`
	TokenType          string    `json:"token_type"`
	ExpiresIn          int       `json:"expires_in"`
	RefreshToken       string    `json:"refresh_token"`
	Scope              string    `json:"scope"`
	LastAuthentication time.Time `json:"-"`
}

// IsEmpty reports whether the token has not been populated.
func (tk TokenAccess) IsEmpty() bool { return tk == TokenAccess{} }

// isExpired reports whether the token has passed its validity window,
// accounting for the grace period defined by tokenExpiryGraceSec.
func (tk TokenAccess) isExpired() bool {
	expiry := tk.LastAuthentication.Add(time.Duration(tk.ExpiresIn) * time.Second)
	return !expiry.After(time.Now())
}
