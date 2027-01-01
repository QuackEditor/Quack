package toolpath

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestInheritedEnvironment(t *testing.T) {
	keys := []string{
		"SSH_AUTH_SOCK", "SSH_AGENT_PID", "GPG_AGENT_INFO", "AWS_ACCESS_KEY_ID",
		"GOOGLE_APPLICATION_CREDENTIALS", "KUBECONFIG", "DOCKER_AUTH_CONFIG", "NETRC",
		"git_askpass", "SSH_ASKPASS", "DEMO_TOKEN", "some_Password", "PASSWD", "demo_secret",
		"API_KEY", "DEMO_APIKEY", "AWS_SECRET_ACCESS_KEY", "DEMO_PRIVATE_KEY",
		"DEMO_CREDENTIALS", "Demo_Connection_String", "DATABASE_URL", "PGPASSWORD", "MYSQL_PWD", "TEST_SECRET_KEY", "KEY_PASSPHRASE", "POSTGRES_URL", "REDIS_URL",
	}
	safe := []string{"SAFE_SETTING", "DEMO_TOKENIZER", "DEMO_API_KEY_LABEL", "DEMO_NOTASECRET"}
	for _, k := range keys {
		t.Setenv(k, "sample=value")
	}
	for _, k := range safe {
		t.Setenv(k, "a=b")
	}
	for name, env := range map[string][]string{"helper": InheritedEnvironment(), "tool": (Lookup{}).Environment(t.TempDir())} {
		for _, k := range keys {
			if slices.ContainsFunc(env, func(pair string) bool {
				key, _, _ := strings.Cut(pair, "=")
				return strings.EqualFold(key, k)
			}) {
				t.Errorf("%s inherited %s", name, k)
			}
			if os.Getenv(k) != "sample=value" {
				t.Errorf("filtering changed %s in the parent process", k)
			}
		}
		for _, k := range safe {
			if !slices.Contains(env, k+"=a=b") {
				t.Errorf("%s: lost regular value for %s", name, k)
			}
		}
	}
}

func TestSecurityRuntimePaths(t *testing.T) {
	root, trusted := t.TempDir(), t.TempDir()
	for _, key := range []string{"PYTHONPATH", "NODE_PATH", "LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH"} {
		t.Setenv(key, strings.Join([]string{".", "", root, "relative", trusted}, string(os.PathListSeparator)))
		if !slices.Contains((Lookup{}).Environment(root), key+"="+trusted) {
			t.Error(key)
		}
	}
}
