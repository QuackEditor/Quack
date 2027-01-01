package gitguard

import (
	"net/url"
	"strings"
)

// RemoteAddress exposes a provider and repository path to extensions. Never
// put the original user info, URL query or fragment on the extension wire.
func RemoteAddress(address string) (server, path string) {
	if strings.ContainsAny(address, "\r\n\x00") {
		return "", ""
	}
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" || (u.Scheme != "ssh" && u.Scheme != "git" && u.Scheme != "http" && u.Scheme != "https") {
			return "", ""
		}
		server, path = u.Hostname(), u.Path
		if u.Scheme == "https" && u.Port() != "" && u.Port() != "443" {
			server += ":" + u.Port()
		}
	} else if host, rest, ok := strings.Cut(address, ":"); ok && !strings.ContainsAny(host, `/\`) && len(host) > 1 {
		server, path = host[strings.LastIndexByte(host, '@')+1:], rest
		path, _, _ = strings.Cut(path, "?")
		path, _, _ = strings.Cut(path, "#")
		if strings.Contains(path, "@") || strings.HasPrefix(path, ":") {
			return "", ""
		}
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if path == "" || server == "" {
		return "", ""
	}
	return strings.ToLower(server), path
}
