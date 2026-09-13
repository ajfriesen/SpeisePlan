package view

import (
	"context"
	"net/http"
	"strings"
)

type basePathKey struct{}

// WithBasePath tags the request with the prefix it is being served under, so
// pages can emit a matching <base href>.
//
// Home Assistant ingress serves the add-on from /api/hassio_ingress/<token>/,
// strips that prefix before the request reaches us (so routing is unaffected),
// and passes the prefix back in X-Ingress-Path. The token is per session, so
// this has to be read per request rather than configured once. Served directly,
// the header is absent and everything resolves against "/" as before.
func WithBasePath(r *http.Request) *http.Request {
	prefix := strings.TrimSpace(r.Header.Get("X-Ingress-Path"))
	if prefix == "" {
		return r
	}
	// Only accept a plain absolute path: anything else is a client trying to
	// steer where the page loads its scripts from.
	if !strings.HasPrefix(prefix, "/") || strings.HasPrefix(prefix, "//") || strings.ContainsAny(prefix, "\\\"'<>") {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), basePathKey{}, strings.TrimSuffix(prefix, "/")+"/"))
}

// BasePath is what every relative URL on the page resolves against. It always
// ends in a slash, so <base href> composes correctly.
func BasePath(ctx context.Context) string {
	if p, ok := ctx.Value(basePathKey{}).(string); ok {
		return p
	}
	return "/"
}

// PhotoSrc turns a stored photo_path into something a page can use. Local
// photos are stored root-anchored ("/photos/12.webp?v=…") but have to be
// relative to survive an ingress prefix; externally hosted ones are absolute
// URLs and must be left alone.
func PhotoSrc(p string) string {
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}
	return strings.TrimPrefix(p, "/")
}
