// Package httpbridge describes one quack-ext download. The request travels on
// stdin so credentials and signed URLs never appear on the command line.
package httpbridge

import (
	"net/url"
	"time"
)

type Kind string

const (
	RemoteHelper Kind = "remote-helper"
	Avatar       Kind = "avatar"
	Author       Kind = "author"
	Registry     Kind = "registry"
	Markdown     Kind = "markdown"
)

type Request struct {
	Kind                  Kind
	URL                   string
	Limit                 int64
	Accept, Authorization string
}

func (q Request) Timeout() time.Duration {
	switch q.Kind {
	case RemoteHelper:
		return 90 * time.Second
	case Avatar, Author:
		return 6 * time.Second
	default:
		return 12 * time.Second
	}
}

// Response is one JSON line followed by the raw body on success.
type Response struct {
	Status  int
	Limited bool
	RetryAt time.Time
}

func Gravatar(host string) bool {
	return host == "www.gravatar.com" || host == "gravatar.com" || host == "secure.gravatar.com"
}

// Check both the initial picture and every redirect, including signed
// bucket URLs returned by Gitea and Bitbucket.
func AvatarURL(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch u.Host {
	case "github.com", "avatars.githubusercontent.com", "gitlab.com", "codeberg.org",
		"bitbucket.org", "avatar-management--avatars.us-west-2.prod.public.atl-paas.net",
		"gitea.com", "4d3e0f26919f429c2b0092fb846c818a.r2.cloudflarestorage.com",
		"gitee.com", "foruda.gitee.com":
		return true
	}
	return Gravatar(u.Host)
}
