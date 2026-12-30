package termbridge

import (
	"runtime"
	"testing"
)

func TestLocalDirectory(t *testing.T) {
	type test struct{ report, base, want string }
	tests := []test{
		{"/work/a", "/work", "/work/a"},
		{"file:///work/a%20b", "/work", "/work/a b"},
		{"file://host/work", "/", "/work"},
		{"work", "/", ""},
		{"file://%zz", "/", ""},
	}
	if runtime.GOOS == "windows" {
		tests = []test{
			{`C:\work`, `D:\x`, `C:\work`},
			{"file:///C:/work/a%20b", `D:\x`, `C:\work\a b`},
			{"file://host/C:/work", `D:\x`, `C:\work`},
			{"file://///server.example/share/dir", `C:\x`, ""},
			{"file:////server.example/share/dir", `C:\x`, ""},
			{`\\server.example\share\dir`, `C:\x`, ""},
			{"//server.example/share/dir", `C:\x`, ""},
			{`\\?\UNC\server.example\share\dir`, `C:\x`, ""},
			{`\\.\pipe\x`, `C:\x`, ""},
			{`\??\UNC\server.example\share`, `C:\x`, ""},
			{`\\server\share\a`, `\\SERVER\share`, `\\server\share\a`}, // the project is on it
			{`\\server\other\a`, `\\server\share`, ""},
			{`work`, `C:\x`, ""},
		}
	}
	for _, v := range tests {
		if got := LocalDirectory(v.report, v.base); got != v.want {
			t.Errorf("%q from %q: got %q, want %q", v.report, v.base, got, v.want)
		}
	}
}
