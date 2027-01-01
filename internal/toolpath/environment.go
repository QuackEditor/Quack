package toolpath

import (
	"os"
	"strings"
)

// InheritedEnvironment removes common ambient credentials from helpers and
// native tools. Native tools still have the operating system permissions of the user.
// User shells and the editor's own Git operations keep their usual environment.
func InheritedEnvironment() []string {
	env := os.Environ()
	out := env[:0]
	for _, pair := range env {
		key, _, _ := strings.Cut(pair, "=")
		key = strings.ToUpper(key)
		switch key {
		case "PGPASSWORD", "MYSQL_PWD", "SSH_AUTH_SOCK", "SSH_AGENT_PID", "GPG_AGENT_INFO", "AWS_ACCESS_KEY_ID", "GOOGLE_APPLICATION_CREDENTIALS", "KUBECONFIG", "DOCKER_AUTH_CONFIG", "NETRC", "GIT_ASKPASS", "SSH_ASKPASS":
			continue
		}
		secret := false
		for _, suffix := range []string{"TOKEN", "PASSWORD", "PASSWD", "SECRET", "API_KEY", "APIKEY", "ACCESS_KEY", "PRIVATE_KEY", "CREDENTIALS", "CONNECTION_STRING", "DATABASE_URL", "SECRET_KEY", "PASSPHRASE", "POSTGRES_URL", "REDIS_URL"} {
			if key == suffix || strings.HasSuffix(key, "_"+suffix) {
				secret = true
				break
			}
		}
		if !secret {
			out = append(out, pair)
		}
	}
	return out
}
