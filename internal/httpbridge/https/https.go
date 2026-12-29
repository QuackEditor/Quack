// Package https implements the download command. Only the helper links HTTP.
package https

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"

	"github.com/QuackEditor/Quack/internal/httpbridge"
	"github.com/QuackEditor/Quack/internal/registry"
)

// Markdown may come from an untrusted repository. Check the actual dial
// target after DNS resolution and bypass proxies and redirects.
func publicAddress(_, address string, _ syscall.RawConn) error {
	endpoint, err := netip.ParseAddrPort(address)
	ip := endpoint.Addr().Unmap()
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return errors.New("non-public image address")
	}
	return nil
}

func Serve(ctx context.Context, q httpbridge.Request, out io.Writer, transport http.RoundTripper) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.URL, nil)
	if err != nil {
		return err
	}
	u := req.URL
	if u.Scheme != "https" || u.User != nil || u.Hostname() == "" || q.Limit <= 0 || q.Limit > 64<<20 {
		return errors.New("invalid download")
	}
	client := http.Client{Timeout: q.Timeout(), Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	switch q.Kind {
	case httpbridge.Avatar, httpbridge.Author:
		req.Header.Set("User-Agent", "Quack-Git-Avatars")
		if q.Kind == httpbridge.Avatar {
			if !httpbridge.AvatarURL(u) {
				return errors.New("invalid avatar address")
			}
			client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
				if len(via) >= 4 || !httpbridge.AvatarURL(next.URL) {
					return http.ErrUseLastResponse
				}
				return nil
			}
		} else {
			// Only the provider API receives credentials. Never follow redirects.
			if q.Accept != "" {
				req.Header.Set("Accept", q.Accept)
			}
			if q.Authorization != "" {
				req.Header.Set("Authorization", q.Authorization)
			}
		}
	case httpbridge.Registry:
		if !registry.ValidURL(q.URL) {
			return errors.New("invalid registry address")
		}
	case httpbridge.Markdown:
		if !registry.WebLink(q.URL) || u.Port() != "" && u.Port() != "443" {
			return errors.New("invalid image address")
		}
		client.Transport = &http.Transport{DialContext: (&net.Dialer{Control: publicAddress}).DialContext}
	case httpbridge.WebView:
		// GitHub redirects the pinned archive to a signed asset URL.
		client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if len(via) >= 10 || next.URL.Scheme != "https" || next.URL.User != nil {
				return http.ErrUseLastResponse
			}
			return nil
		}
	default:
		return errors.New("unknown download")
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	reply := httpbridge.Response{Status: res.StatusCode}
	if q.Kind == httpbridge.Avatar || q.Kind == httpbridge.Author {
		exhausted := res.Header.Get("X-RateLimit-Remaining") == "0"
		reply.Limited = exhausted || res.Header.Get("Retry-After") != ""
		if exhausted || res.StatusCode == 429 || res.StatusCode == 401 || res.StatusCode == 403 {
			reply.RetryAt = avatarBackoff(res.Header, time.Now())
		}
	}
	if err := json.NewEncoder(out).Encode(reply); err != nil || reply.Status != http.StatusOK {
		return err
	}
	if res.ContentLength > q.Limit {
		return errors.New("download too large")
	}
	n, err := io.Copy(out, io.LimitReader(res.Body, q.Limit+1))
	if n > q.Limit {
		return errors.New("download too large")
	}
	return err
}

func avatarBackoff(h http.Header, now time.Time) time.Time {
	if seconds, err := strconv.Atoi(h.Get("Retry-After")); err == nil && seconds > 0 {
		return now.Add(time.Duration(min(seconds, 86400)) * time.Second)
	}
	if t, err := http.ParseTime(h.Get("Retry-After")); err == nil && t.After(now) {
		return t
	}
	if unix, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && unix > now.Unix() {
		return time.Unix(unix, 0)
	}
	return now.Add(time.Minute)
}
