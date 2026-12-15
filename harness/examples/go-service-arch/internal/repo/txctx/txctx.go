// Package txctx carries an opaque transaction session inside context.Context
// without exposing any storage driver type (*gorm.DB, *sql.Tx) to services.
package txctx

import "context"

type key struct{}

// Session is an opaque marker implemented by persist/memory transaction sessions.
type Session interface {
	SessionID() string
}

// WithSession attaches an active transaction session to ctx.
func WithSession(ctx context.Context, s Session) context.Context {
	return context.WithValue(ctx, key{}, s)
}

// From extracts the active transaction session from ctx, if any.
func From(ctx context.Context) (Session, bool) {
	if ctx == nil {
		return nil, false
	}
	s, ok := ctx.Value(key{}).(Session)
	return s, ok && s != nil
}
