// Package tracing carries the request id across the service boundary, so one
// identifier links the auth-service log line to the user-service log line it
// caused.
package tracing

import "context"

type requestIDKey struct{}

const RequestIDHeader = "X-Request-Id"

func WithRequestID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, requestIDKey{}, id)
}

func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}
