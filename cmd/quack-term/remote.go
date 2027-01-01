package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"unicode/utf16"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

// Pass working directories and task arguments as data, even for programs
// with spaces or shell punctuation in their names.
func remoteLaunch(q tb.Request) string {
	dir := q.Dir
	if q.WindowsSSH {
		dir = strings.TrimPrefix(dir, "/")
	}
	data, _ := json.Marshal(struct {
		Dir  string
		Args []string
	}{dir, q.Task})
	payload := base64.StdEncoding.EncodeToString(data)
	if !q.WindowsSSH {
		return "python3 -I -S -c 'import json,base64,os;q=json.loads(base64.b64decode(\"" + payload + "\"));os.chdir(q[\"Dir\"]);a=q[\"Args\"];os.execvp(a[0],a)'"
	}
	script := "$ErrorActionPreference='Stop'; $q=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + payload + "'))|ConvertFrom-Json;Set-Location -LiteralPath $q.Dir; if ($q.Args) { $a=@($q.Args | Select-Object -Skip 1); & $q.Args[0] @a; exit $LASTEXITCODE } else { powershell.exe -NoLogo }"
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, utf16.Encode([]rune(script)))
	return "powershell.exe -NoProfile -EncodedCommand " + base64.StdEncoding.EncodeToString(buf.Bytes())
}
