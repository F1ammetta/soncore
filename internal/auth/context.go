package auth

import "context"

// claimsKey is the context key for an authenticated Web UI session.
type claimsKey struct{}

// WithClaims attaches the validated session claims to a request context.
func WithClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, claimsKey{}, c)
}

// ClaimsFrom returns the session claims, if the request was authenticated.
func ClaimsFrom(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(claimsKey{}).(*Claims)
	return c, ok
}
