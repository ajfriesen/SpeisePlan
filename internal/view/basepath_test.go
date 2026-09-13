package view

import (
	"net/http/httptest"
	"testing"
)

func TestBasePath(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{name: "served directly", header: "", want: "/"},
		{name: "ingress prefix gains a trailing slash", header: "/api/hassio_ingress/abc123", want: "/api/hassio_ingress/abc123/"},
		{name: "trailing slash is not doubled", header: "/api/hassio_ingress/abc123/", want: "/api/hassio_ingress/abc123/"},
		{name: "surrounding whitespace", header: "  /api/hassio_ingress/abc123  ", want: "/api/hassio_ingress/abc123/"},

		// A page that loads its scripts from wherever a header says is a page
		// anyone on the network can rewrite, so anything odd falls back to "/".
		{name: "protocol-relative is rejected", header: "//evil.example", want: "/"},
		{name: "absolute URL is rejected", header: "https://evil.example", want: "/"},
		{name: "relative path is rejected", header: "api/hassio_ingress/x", want: "/"},
		{name: "quote break-out is rejected", header: `/x"><script>`, want: "/"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			if tc.header != "" {
				r.Header.Set("X-Ingress-Path", tc.header)
			}
			if got := BasePath(WithBasePath(r).Context()); got != tc.want {
				t.Errorf("BasePath = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPhotoSrc(t *testing.T) {
	for in, want := range map[string]string{
		"/photos/12.webp":           "photos/12.webp",       // local: must survive a prefix
		"/photos/12.webp?v=123":     "photos/12.webp?v=123", // cache-buster preserved
		"https://example.com/a.jpg": "https://example.com/a.jpg",
		"http://example.com/a.jpg":  "http://example.com/a.jpg",
		"":                          "",
	} {
		if got := PhotoSrc(in); got != want {
			t.Errorf("PhotoSrc(%q) = %q, want %q", in, got, want)
		}
	}
}
