package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	_ "golang.org/x/image/webp"
)

// Leave room for base64 and metadata in a 256 KiB WebView message.
const maxImageBytes = 128 << 10

// Public images use the same host permissions as http.fetch. Construct a new
// GET here so an account, cookies or extension headers cannot travel with it.
func fetchImage(ctx context.Context, m *extbridge.Manifest, raw string) (string, error) {
	if _, err := allowedURL(m, raw); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	req.Header.Set("Accept", "image/png, image/jpeg, image/webp")
	req.Header.Set("User-Agent", "Quack-extension")
	res, err := requestHTTP(req, publicRedirect(m, nil))
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", extbridge.Errorf(extbridge.Network, "The server answered "+strconv.Itoa(res.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxImageBytes+1))
	if err != nil {
		return "", extbridge.Errorf(extbridge.Network, err.Error())
	}
	if len(b) > maxImageBytes {
		return "", extbridge.Errorf(extbridge.TooLarge, "The image is over 128 KiB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		return "", extbridge.Errorf(extbridge.InvalidArgument, "Expected a PNG, JPEG or WebP image")
	}
	if max(cfg.Width, cfg.Height) > 1024 {
		return "", extbridge.Errorf(extbridge.TooLarge, "The image is over 1024 pixels per side")
	}
	return "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}
