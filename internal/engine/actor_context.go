package engine

import "context"

type actorContextKey struct{}

func WithAuthenticatedActor(ctx context.Context, actor string) context.Context {
	if actor == "" {
		return ctx
	}
	return context.WithValue(ctx, actorContextKey{}, actor)
}

func authenticatedActor(ctx context.Context) (string, bool) {
	actor, ok := ctx.Value(actorContextKey{}).(string)
	return actor, ok && actor != ""
}

type tokenContextKey struct{}

// WithForwardedToken carries the caller's forwarded assertion token on
// the request context so the Engine's IPC hops can present the caller's
// identity to surfaces that re-authorize at the Agent boundary.
func WithForwardedToken(ctx context.Context, token string) context.Context {
	if token == "" {
		return ctx
	}
	return context.WithValue(ctx, tokenContextKey{}, token)
}

func forwardedToken(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(tokenContextKey{}).(string)
	return token, ok && token != ""
}
