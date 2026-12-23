package rfc9111

import (
	"net/http"
	"reflect"
	"testing"
)

func TestConditional(t *testing.T) {
	modified := httpDate(0)

	tests := []struct {
		name   string
		stored http.Header
		want   http.Header
	}{
		{"4.3.1 both validators", fields("ETag", `W/"a"`, "Last-Modified", modified), fields("If-None-Match", `W/"a"`, "If-Modified-Since", modified)},
		{"4.3.1 only ETag", fields("ETag", `"a"`), fields("If-None-Match", `"a"`)},
		{"4.3.1 only Last-Modified", fields("Last-Modified", modified), fields("If-Modified-Since", modified)},
		{"4.3.1 no validator", fields("Date", modified), fields()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Conditional(Stored{Header: test.stored}); !reflect.DeepEqual(got, test.want) {
				t.Errorf("Conditional = %v, want %v", got, test.want)
			}
		})
	}
}

func TestFreshen(t *testing.T) {
	stored := fields(
		"Age", "500",
		"Cache-Control", "max-age=60",
		"Content-Length", "10",
		"Content-Type", "text/plain",
		"Date", httpDate(0),
		"ETag", `"a"`,
		"X-Old", "kept",
		"X-Many", "1",
		"X-Many", "2",
	)
	before := stored.Clone()

	got, ok := Freshen(stored, fields(
		"Cache-Control", "max-age=90",
		"Connection", "X-Hop",
		"Content-Encoding", "gzip",
		"Content-Length", "0",
		"Content-Range", "bytes 0-1/2",
		"Date", httpDate(1),
		"ETag", `"a"`,
		"Keep-Alive", "timeout=5",
		"Set-Cookie", "session=x",
		"Transfer-Encoding", "chunked",
		"X-Hop", "1",
		"X-Many", "3",
		"X-New", "added",
	))

	want := fields(
		"Cache-Control", "max-age=90",
		"Content-Length", "10",
		"Content-Type", "text/plain",
		"Date", httpDate(1),
		"ETag", `"a"`,
		"X-Many", "3",
		"X-New", "added",
		"X-Old", "kept",
	)

	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("Freshen = %v\ngot  %v\nwant %v", ok, got, want)
	}

	if !reflect.DeepEqual(stored, before) {
		t.Errorf("stored header was modified: %v", stored)
	}
}

func TestFreshenValidatorMismatch(t *testing.T) {
	tests := []struct {
		name     string
		stored   string
		received string
		want     bool
	}{
		{"4.3.4 same strong", `"a"`, `"a"`, true},
		{"4.3.4 other strong", `"a"`, `"b"`, false},
		{"4.3.4 strong over weak", `W/"a"`, `"b"`, false},
		{"4.3.4 weak compares by opaque tag", `W/"a"`, `"a"`, true},
		{"4.3.4 other weak", `W/"a"`, `W/"b"`, false},
		{"4.3.4 304 without ETag", `"a"`, "", true},
		{"4.3.4 stored without ETag", "", `"b"`, true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, ok := Freshen(fields("ETag", test.stored), fields("ETag", test.received)); ok != test.want {
				t.Errorf("Freshen ok = %v, want %v", ok, test.want)
			}
		})
	}
}
