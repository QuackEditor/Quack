package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/httpbridge"
	"github.com/QuackEditor/Quack/internal/httpbridge/https"
)

// Exercise both ends of the wire format against the fixture transport.
func fakeDownload(transport http.RoundTripper) fetchFunc {
	return func(ctx context.Context, q httpbridge.Request) ([]byte, httpbridge.Response, error) {
		var out bytes.Buffer
		if err := https.Serve(ctx, q, &out, transport); err != nil {
			return nil, httpbridge.Response{}, err
		}
		var data []byte
		res, err := readDownload(&out, q.Limit, func(r io.Reader) error {
			var err error
			data, err = io.ReadAll(r)
			return err
		})
		return data, res, err
	}
}

func TestDownloadStream(t *testing.T) {
	header := `{"Status":200}` + "\n"
	for _, tc := range []struct {
		input string
		ok    bool
	}{
		{header + "\x00\n\xff", true}, {header + "1234", false},
		{strings.Repeat(" ", 4096) + header, false}, {`{"Status":404}` + "\n", false}, {"broken", false},
	} {
		var dst bytes.Buffer
		_, err := readDownload(strings.NewReader(tc.input), 3, func(r io.Reader) error {
			_, err := io.Copy(&dst, r)
			return err
		})
		if (err == nil) != tc.ok || tc.ok && dst.String() != "\x00\n\xff" {
			t.Fatalf("read %q, error %v", dst.Bytes(), err)
		}
	}
}

// Exercise the actual subprocess, TLS, pipe and exit status without using
// the network outside this machine. SSL_CERT_FILE is supported on Linux.
func TestDownloadHelper(t *testing.T) {
	bin := os.Getenv("QUACK_EXT")
	if bin == "" || runtime.GOOS != "linux" {
		t.Skip("set QUACK_EXT to the path of quack-ext on Linux")
	}
	bin, err := filepath.Abs(bin)
	must(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	disconnected := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cancel":
			cancel()
			<-r.Context().Done()
			close(disconnected)
		case "/short":
			w.Header().Set("Content-Length", "8")
			io.WriteString(w, "short")
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			io.WriteString(w, "\x00\n\xff")
		}
	}))
	defer server.Close()
	cert := filepath.Join(t.TempDir(), "local.pem")
	must(t, os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
	t.Setenv("SSL_CERT_FILE", cert)
	for _, path := range []string{"/ok", "/short", "/redirect", "/cancel"} {
		var dst bytes.Buffer
		q := httpbridge.Request{Kind: httpbridge.Registry, URL: server.URL + path, Limit: 8}
		res, err := runDownload(ctx, bin, q, func(r io.Reader) error {
			_, err := io.Copy(&dst, r)
			return err
		})
		switch path {
		case "/ok":
			if err != nil || dst.String() != "\x00\n\xff" {
				t.Fatal(dst.Bytes(), err)
			}
		case "/short":
			if err == nil || dst.String() != "short" {
				t.Fatal("expected a partial transfer and failed helper", dst.String(), err)
			}
		case "/redirect":
			if err == nil || res.Status != 302 {
				t.Fatal(res, err)
			}
		case "/cancel":
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			select {
			case <-disconnected:
			case <-time.After(2 * time.Second):
				t.Fatal("helper still connected")
			}
		}
	}
}
