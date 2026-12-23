package rfc9111

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestVaryNames(t *testing.T) {
	tests := []struct {
		name   string
		header http.Header
		want   []string
		star   bool
	}{
		{"4.1 no Vary", fields(), nil, false},
		{"4.1 star", fields("Vary", "*"), nil, true},
		{"4.1 star inside a list", fields("Vary", "Accept", "Vary", "Cookie, *"), nil, true},
		{"4.1 repeated, mixed case, several lines", fields("Vary", "Cookie, ACCEPT,, cookie", "Vary", "accept"), []string{"accept", "cookie"}, false},
		{"Content-Encoding without Vary", fields("Content-Encoding", "gzip"), []string{"accept-encoding"}, false},
		{"Content-Encoding with Vary", fields("Content-Encoding", "gzip", "Vary", "Accept-Encoding"), []string{"accept-encoding"}, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			names, star := VaryNames(test.header)

			if !slices.Equal(names, test.want) || star != test.star {
				t.Errorf("VaryNames = %v %v, want %v %v", names, star, test.want, test.star)
			}
		})
	}
}

func TestVariantKey(t *testing.T) {
	const primary = "https://a.test/x"

	sent := fields("Accept", "text/html", "Cookie", "a=b")
	want := VariantKey(primary, []string{"accept", "cookie"}, sent)

	same := map[string]string{
		"order":            VariantKey(primary, []string{"cookie", "accept"}, sent),
		"case and repeats": VariantKey(primary, []string{"Cookie", "ACCEPT", "accept"}, sent),
	}

	for name, got := range same {
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}

	other := map[string]string{
		"value":   VariantKey(primary, []string{"accept", "cookie"}, fields("Accept", "text/html", "Cookie", "a=c")),
		"names":   VariantKey(primary, []string{"accept"}, sent),
		"primary": VariantKey("http://a.test/x", []string{"accept", "cookie"}, sent),
	}

	for name, got := range other {
		if got == want {
			t.Errorf("%s: the key should have changed", name)
		}
	}

	names := []string{"X-A"}

	if VariantKey(primary, names, fields()) != VariantKey(primary, names, fields("X-A", "")) {
		t.Error("absent and empty should give the same key")
	}

	if VariantKey(primary, names, fields("X-A", "1", "X-A", "2")) != VariantKey(primary, names, fields("X-A", "1, 2")) {
		t.Error("two lines and one list should give the same key")
	}

	if VariantKey(primary, names, fields("X-A", "1,2")) != VariantKey(primary, names, fields("X-A", "1 ,  2")) {
		t.Error("the space around a comma should not change the key")
	}

	if VariantKey(primary, names, fields("X-A", `"1,2"`)) == VariantKey(primary, names, fields("X-A", `"1, 2"`)) {
		t.Error("the space inside quotes is content")
	}

	language := []string{"Accept-Language"}

	if VariantKey(primary, language, fields("Accept-Language", "pt-BR")) != VariantKey(primary, language, fields("Accept-Language", "pt-br")) {
		t.Error("language tags are case-insensitive")
	}

	if VariantKey(primary, names, fields("X-A", "a")) == VariantKey(primary, names, fields("X-A", "A")) {
		t.Error("the case of an unknown header is content")
	}

	if VariantKey(primary, []string{"a"}, fields("A", "b:")) == VariantKey(primary, []string{"a:b"}, fields()) {
		t.Error("name and value should not run together")
	}
}

func TestVariantKeyKeepsNames(t *testing.T) {
	names := []string{"X-B", "X-A"}
	VariantKey("http://a.test/", names, fields())

	if !slices.Equal(names, []string{"X-B", "X-A"}) {
		t.Errorf("names were modified: %v", names)
	}
}

func TestTags(t *testing.T) {
	got := Tags(fields("Surrogate-Key", "a  b", "Surrogate-Key", "c", "Cache-Tag", "d, produto 1,,a", "X-Other", "z"))

	if want := []string{"a", "b", "c", "d", "produto 1"}; !slices.Equal(got, want) {
		t.Errorf("Tags = %q, want %q", got, want)
	}

	many := fields()

	for i := range 70 {
		many.Add("Cache-Tag", fmt.Sprint(i))
	}

	if got := Tags(many); len(got) != 64 {
		t.Errorf("len(Tags) = %d, want 64", len(got))
	}
}
