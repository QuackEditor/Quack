package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestHTTPImage(t *testing.T) {
	src := func(width int) string {
		var b bytes.Buffer
		must(t, png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, width, 1))))
		return b.String()
	}
	picture, wide := src(3), src(1025)
	old := transport
	defer func() { transport = old }()
	transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Error("not an anonymous GET")
		}
		res := &http.Response{StatusCode: 200, Header: make(http.Header), Request: req}
		body := picture
		switch req.URL.String() {
		case "https://api.example.com/picture":
			res.StatusCode = 302
			res.Header.Set("Location", "https://cdn.example.com/image")
		case "https://cdn.example.com/image":
		case "https://api.example.com/forbidden":
			res.StatusCode = 302
			res.Header.Set("Location", "https://undeclared.example.com/")
		case "https://api.example.com/html":
			body = "<html>not an image</html>"
			res.Header.Set("Content-Type", "image/png")
		case "https://api.example.com/wide":
			body = wide
		case "https://api.example.com/big":
			body = strings.Repeat("x", maxImageBytes+1)
		case "https://api.example.com/missing":
			res.StatusCode = 404
		default:
			t.Errorf("unexpected request %s", req.URL)
		}
		res.Body = io.NopCloser(strings.NewReader(body))
		return res, nil
	})
	w := open(t, program(`
 const get = async (path:string) => {
   try { return await http.image("https://api.example.com/"+path,{signal:ctx.signal}) }
   catch (e) {return e.code}
 }
 const values=[]
 for(const name of ["picture","forbidden","html","wide","big","missing"]) values.push(await get(name))
 await ui.notify(values.join(" "))
 `))
	w.expect("go", strings.TrimSpace(strings.Repeat("PermissionDenied ", 6)))
	must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(strings.Replace(testManifest, `"api":1,`, `"api":16,`, 1)), 0600))
	openHostAgain(t, w).expect("go", "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte(picture))+" PermissionDenied InvalidArgument TooLarge TooLarge Network")
}

func TestImageHostPermissions(t *testing.T) {
	m, err := extbridge.ParseManifest([]byte(testManifest))
	must(t, err)
	for _, raw := range []string{"http://api.example.com/a", "https://user@api.example.com/a", "https://other.example.com/"} {
		if _, err := fetchImage(t.Context(), m, raw); extbridge.AsError(err) == nil || extbridge.AsError(err).Code != extbridge.PermissionDenied {
			t.Fatal(raw, err)
		}
	}
}
