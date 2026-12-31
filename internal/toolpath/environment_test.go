package toolpath

import (
	"os"
	"slices"
	"testing"
)

func TestInheritedEnvironment(t *testing.T) {
	keys := []string{"DEMO_TOKEN", "API_KEY", "some_Password", "SSH_AUTH_SOCK", "AWS_SECRET_ACCESS_KEY", "DATABASE_URL", "DEMO_PRIVATE_KEY", "GOOGLE_APPLICATION_CREDENTIALS"}
	for _, k := range keys {
		t.Setenv(k, "sample")
	}
	t.Setenv("SAFE_SETTING", "a=b")
	for _, env := range [][]string{InheritedEnvironment(), (Lookup{}).Environment(t.TempDir())} {
		for _, k := range keys {
			if slices.Contains(env, k+"=sample") || os.Getenv(k) != "sample" {
				t.Errorf("unexpected handling of %s", k)
			}
		}
		if !slices.Contains(env, "SAFE_SETTING=a=b") {
			t.Fatal("lost regular value")
		}
	}
}
