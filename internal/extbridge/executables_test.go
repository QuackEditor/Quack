package extbridge

import (
	"slices"
	"testing"
)

func TestExecutableDeclarations(t *testing.T) {
	for _, name := range []string{"", ".", "..", "~/bin/x", "./gradlew", "/bin/sh", "C:java", "a\\b", "foo*", "java -jar", "$(ls)", "foo|bar", "$JAVA_HOME", "java;echo", "'java'"} {
		if (Permissions{Executables: []string{name}}).validatePrograms() == nil {
			t.Errorf("accepted %q", name)
		}
	}
	p := Permissions{Programs: map[string][]string{"java": {"java", "-version"}}}
	args := []string{}
	if _, e := p.ExecArguments(Exec{Program: "java", Args: &args}); e == nil {
		t.Fatal("fixed permission allowed arbitrary arguments")
	}
	digest := p.Digest()
	p.Executables = []string{"java", "g++"}
	if p.Digest() == digest || p.validatePrograms() != nil {
		t.Fatal("new permission not recognized")
	}
	for _, name := range []string{"javac", "/bin/java", "./java"} {
		if _, e := p.ExecArguments(Exec{Program: name, Args: &args}); e == nil {
			t.Error(name)
		}
	}
	if got, e := p.ExecArguments(Exec{Program: "java", Args: &args}); e != nil || !slices.Equal(got, []string{"java"}) {
		t.Fatal(got, e)
	}
	if got, e := p.ExecArguments(Exec{Program: "java"}); e != nil || !slices.Equal(got, p.Programs["java"]) {
		t.Fatal(got, e)
	}
}
