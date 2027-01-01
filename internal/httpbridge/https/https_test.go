package https

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/httpbridge"
)

func TestMarkdownAddress(t *testing.T) {
	for _, address := range []string{"127.0.0.1:443", "[::1]:443", "[::ffff:10.0.0.1]:443", "169.254.1.1:443", "[fc00::1]:443", "bad", "100.64.1.1:443", "0.1.2.3:443", "198.19.1.1:443", "240.0.0.1:443", "[64:ff9b::a00:1]:443",
		"192.0.0.1:443", "192.0.2.1:443", "198.51.100.1:443", "203.0.113.1:443",
		"[100::1]:443", "[2001:db8::1]:443", "[::ffff:192.0.2.1]:443", "[64:ff9b:1::1]:443"} {
		if PublicAddress("", address, nil) == nil {
			t.Errorf("allowed %s", address)
		}
	}
	if err := PublicAddress("", "1.1.1.1:443", nil); err != nil {
		t.Fatal(err)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAvatarRedirects(t *testing.T) {
	for _, tc := range []struct {
		kind   httpbridge.Kind
		target string
		want   int
	}{
		{httpbridge.Author, "https://github.com/x", 1},
		{httpbridge.Avatar, "https://example.com/x", 1},
		{httpbridge.Avatar, "http://github.com/x", 1},
		{httpbridge.Avatar, "https://avatars.githubusercontent.com/x", 2},
	} {
		calls := 0
		f := transport(func(req *http.Request) (*http.Response, error) {
			calls++
			if (req.Header.Get("Authorization") != "") != (tc.kind == httpbridge.Author && calls == 1) {
				t.Fatal("incorrect authorization")
			}
			r := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}
			if calls == 1 {
				r.StatusCode = 302
				r.Header.Set("Location", tc.target)
			}
			return r, nil
		})
		q := httpbridge.Request{Kind: tc.kind, URL: "https://github.com/a.png", Authorization: "test", Limit: 2}
		var out bytes.Buffer
		if err := Serve(t.Context(), q, &out, f); err != nil || calls != tc.want {
			t.Fatal(tc, calls, err)
		}
	}
}
