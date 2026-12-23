package rfc9111

import (
	"net/http"
	"slices"
	"testing"
)

func TestInvalidationTargets(t *testing.T) {
	const primary = "https://a.test/dir/item?q=1"

	target := []string{"http://a.test/dir/item?q=1", "https://a.test/dir/item?q=1"}
	with := func(paths ...string) []string {
		keys := slices.Clone(target)

		for _, path := range paths {
			keys = append(keys, "http://a.test"+path, "https://a.test"+path)
		}

		return keys
	}

	tests := []struct {
		name   string
		method string
		status int
		header http.Header
		want   []string
	}{
		{"4.4 POST", "POST", 200, nil, target},
		{"4.4 PUT", "PUT", 204, nil, target},
		{"4.4 PATCH", "PATCH", 200, nil, target},
		{"4.4 DELETE", "DELETE", 303, nil, target},
		{"4.4 unknown method", "PURGE", 200, nil, target},
		{"4.4 safe methods", "GET", 200, nil, nil},
		{"4.4 HEAD", "HEAD", 200, nil, nil},
		{"4.4 OPTIONS", "OPTIONS", 200, nil, nil},
		{"4.4 client error", "POST", 404, nil, nil},
		{"4.4 server error", "POST", 500, nil, nil},
		{"4.4 absolute Location", "POST", 201, fields("Location", "https://a.test/new"), with("/new")},
		{"4.4 relative Location", "POST", 201, fields("Location", "new?x=1#top"), with("/dir/new?x=1")},
		{"4.4 Content-Location", "POST", 200, fields("Content-Location", "/list"), with("/list")},
		{"4.4 both", "POST", 201, fields("Location", "/new", "Content-Location", "/list"), with("/new", "/list")},
		{"4.4 repeated target", "POST", 200, fields("Location", "/dir/item?q=1", "Content-Location", "/dir/item?q=1"), target},
		{"4.4 host written differently", "POST", 201, fields("Location", "http://A.TEST.:8080/new"), with("/new")},
		{"4.4 escaped bytes are kept", "POST", 201, fields("Location", "/a%2fb"), with("/a%2fb")},
		{"4.4 host without path", "POST", 201, fields("Location", "https://a.test"), with("/")},
		{"4.4 Location on another host", "POST", 201, fields("Location", "https://b.test/new"), target},
		{"4.4 Location without scheme on another host", "POST", 201, fields("Location", "//b.test/new"), target},
		{"4.4 Location on a longer host", "POST", 201, fields("Location", "https://a.test.evil.test/new"), target},
		{"4.4 Location that is not HTTP", "POST", 201, fields("Location", "mailto:x@a.test"), target},
		{"4.4 malformed Location", "POST", 201, fields("Location", "http://a.test/%zz"), target},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := InvalidationTargets(test.method, primary, test.status, test.header); !slices.Equal(got, test.want) {
				t.Errorf("got  %q\nwant %q", got, test.want)
			}
		})
	}
}

func TestInvalidationTargetsKeepsKeyBytes(t *testing.T) {
	for _, target := range []string{"//a", "/a%2fb", "/a;x=1", "/a/..%2fb", "/a?b=1&a=2", "/a?"} {
		got := InvalidationTargets("POST", "http://a.test"+target, 200, nil)

		if want := []string{"http://a.test" + target, "https://a.test" + target}; !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}

	got := InvalidationTargets("POST", "http://::1/a", 200, fields("Location", "http://[::1]:4151/b"))

	if want := []string{"http://::1/a", "https://::1/a", "http://::1/b", "https://::1/b"}; !slices.Equal(got, want) {
		t.Errorf("IPv6: got %q, want %q", got, want)
	}
}
