module github.com/QuackEditor/Quack

go 1.27.0

toolchain go1.27.5

// Keep treating Windows junctions as links. Project identity, search,
// duplicate and trash depend on it.
godebug (
	winreadlinkvolume=0
	winsymlink=0
)

require (
	browser v0.0.0
	github.com/UserExistsError/conpty v0.1.4
	github.com/alecthomas/chroma/v2 v2.27.0
	github.com/bmatcuk/doublestar/v4 v4.10.0
	github.com/creack/pty v1.1.24
	github.com/editorconfig/editorconfig-core-go/v2 v2.7.0
	github.com/evanw/esbuild v0.28.2
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible
	github.com/godbus/dbus/v5 v5.2.4
	github.com/pkg/sftp v1.13.13
	github.com/ricochet1k/termemu v0.0.0-20261129010000-2864727e575a
	github.com/rivo/uniseg v0.4.7
	github.com/yuin/goldmark v1.7.8
	github.com/yuin/goldmark-highlighting/v2 v2.0.0-20230729083705-37449abec8cc
	github.com/zalando/go-keyring v0.2.9
	golang.org/x/image v0.49.0
	golang.org/x/sys v0.51.0
)

require (
	github.com/danieljoos/wincred v1.2.3 // indirect
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/kr/fs v0.1.0 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	gopkg.in/ini.v1 v1.68.0 // indirect
)

replace browser => github.com/QuackEditor/ombrine-webview v0.0.0-20270102082239-39e7adca1946
