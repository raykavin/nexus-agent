package port

import "context"

type contextKey string

// RequestIDKey is the context key used to propagate the HTTP request ID
// through the call stack so agent and tool logs can be correlated.
const RequestIDKey contextKey = "request_id"

// WithRequestID returns a child context carrying the given request ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, RequestIDKey, id)
}

// RequestIDFromContext extracts the request ID stored by WithRequestID.
// Returns an empty string when the key is absent.
func RequestIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(RequestIDKey).(string)
	return v
}
