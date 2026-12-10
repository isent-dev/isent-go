package isent

import (
	"context"
	"net/http"
	"time"
)

// APIKeyPermission is what an API key may do.
type APIKeyPermission string

// The API key permissions.
const (
	APIKeyFullAccess    APIKeyPermission = "full_access"
	APIKeySendingAccess APIKeyPermission = "sending_access"
)

// APIKeyMode says whether a key sends for real (live) or not (test).
type APIKeyMode string

// The API key modes.
const (
	APIKeyModeLive APIKeyMode = "live"
	APIKeyModeTest APIKeyMode = "test"
)

// APIKey is an API key, without its token.
type APIKey struct {
	// Object is always "api_key".
	Object string `json:"object"`
	// ID starts with key_.
	ID   string `json:"id"`
	Name string `json:"name"`
	// TokenPrefix is the start of the token, to recognise the key.
	TokenPrefix string           `json:"token_prefix"`
	Permission  APIKeyPermission `json:"permission"`
	// DomainID is the one domain a sending_access key may send from; nil for all.
	DomainID   *string    `json:"domain_id"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	// ExpiresAt is when the key stops working; nil when it never does. Keys from `isent login --web` expire, and a
	// key created with an expiring key expires with it.
	ExpiresAt *time.Time `json:"expires_at"`
	// ParentKeyID is the API key this key was created with; nil when a person created it (in the dashboard or with
	// `isent login --web`). Revoking that key revokes this one too.
	ParentKeyID *string `json:"parent_key_id"`
}

// APIKeyCreated is a new API key with its token.
type APIKeyCreated struct {
	APIKey
	// Token is the API key. It is returned only here: store it now.
	Token string `json:"token"`
}

// CreateAPIKeyParams creates an API key.
type CreateAPIKeyParams struct {
	// Name is 1 to 100 characters.
	Name       string           `json:"name"`
	Permission APIKeyPermission `json:"permission,omitempty"`
	// DomainID limits a sending_access key to one domain.
	DomainID *string    `json:"domain_id,omitempty"`
	Mode     APIKeyMode `json:"mode,omitempty"`
}

// APIKeysService manages API keys.
type APIKeysService struct{ client *Client }

// List returns the keys that work now: revoked and expired keys are left out. Tokens are never returned again;
// TokenPrefix identifies a key.
//
// GET /api-keys
func (s *APIKeysService) List(ctx context.Context, opts ...RequestOption) (*List[APIKey], error) {
	return call[List[APIKey]](ctx, s.c(), operation{method: http.MethodGet, path: "/api-keys"}, opts)
}

// Create creates an API key; the answer carries its token, shown only here. A key created with an API key is tied
// to it: revoking that key revokes this one too, and it expires when that key does (ExpiresAt). To rotate a key,
// create the replacement in the dashboard or with a key you keep. A team can hold 50 active keys; past that, Create
// fails with 422 until a key is revoked.
//
// POST /api-keys
func (s *APIKeysService) Create(ctx context.Context, params CreateAPIKeyParams, opts ...RequestOption) (*APIKeyCreated, error) {
	return call[APIKeyCreated](ctx, s.c(), operation{method: http.MethodPost, path: "/api-keys", body: params}, opts)
}

// Delete revokes an API key: requests with it fail from now on. Keys created with this key (their ParentKeyID) are
// revoked too, and the keys they created: to rotate a key, create the replacement in the dashboard or with a key you
// keep.
//
// DELETE /api-keys/{id}
func (s *APIKeysService) Delete(ctx context.Context, id string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/api-keys/%s", id)}, opts)
}
