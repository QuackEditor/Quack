package extbridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/QuackEditor/Quack/internal/localfile"
)

const ManifestName = "quack.json"
const MaxScreenshots = 3
const maxManifestBytes = 512 << 10

// Manifest is the only place that declares commands and permissions, so that
// quack can list them without running the extension.
type Manifest struct {
	InlineHints bool                  `json:"inlineHints,omitempty"`
	Schema      string                `json:"$schema,omitempty"`
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Version     string                `json:"version"`
	Description string                `json:"description,omitempty"`
	Author      string                `json:"author,omitempty"`
	License     string                `json:"license,omitempty"`
	Categories  []string              `json:"categories,omitempty"`
	Icon        string                `json:"icon,omitempty"`
	Screenshots []string              `json:"screenshots,omitempty"`
	API         int                   `json:"api"`
	Main        string                `json:"main,omitempty"` // optional for declarative extensions
	Commands    map[string]Command    `json:"commands,omitempty"`
	StatusBar   map[string]StatusItem `json:"statusBar,omitempty"`
	WebViews    map[string]WebView    `json:"webviews,omitempty"`
	Views       map[string]View       `json:"views,omitempty"`
	Permissions Permissions           `json:"permissions,omitempty"`

	FileAssociations map[string]string            `json:"fileAssociations,omitempty"`
	Themes           map[string]Theme             `json:"themes,omitempty"`
	Snippets         map[string]map[string]string `json:"snippets,omitempty"`
	LanguageServers  map[string]LanguageServer    `json:"languageServers,omitempty"`
}

type MenuCondition struct {
	Extensions []string `json:"extensions"`
}

type Command struct {
	Sidebar  bool           `json:"sidebar,omitempty"`
	Icon     string         `json:"icon,omitempty"`
	Menus    []string       `json:"menus,omitempty"`
	When     *MenuCondition `json:"when,omitempty"`
	Title    string         `json:"title"`
	Shortcut string         `json:"shortcut,omitempty"` // used only while nothing else has it
}

var viewIcons = []string{"flask", "play", "file-play", "cursor", "refresh", "trash", "output", "branch", "check", "clock", "close", "commit", "dot", "download", "file", "folder", "info", "merge", "pencil", "plus", "search", "tag", "upload", "warning"}

// View is a list in the sidebar.
type View struct {
	Icon           string `json:"icon,omitempty"`
	Title          string `json:"title"`
	Shortcut       string `json:"shortcut,omitempty"`
	RefreshOnFocus bool   `json:"refreshOnFocus,omitempty"`
}

// WebView is a self-contained HTML page shipped in the extension.
type WebView struct {
	Icon  string `json:"icon,omitempty"`
	Title string `json:"title"`
	Entry string `json:"entry"`
}

type Permissions struct {
	BackgroundProcesses map[string]string   `json:"backgroundProcesses,omitempty"`
	Processes           map[string][]string `json:"processes,omitempty"`
	Clipboard           string              `json:"clipboard,omitempty"`
	Documents           string              `json:"documents,omitempty"` // read or edit
	Project             string              `json:"project,omitempty"`   // read
	Hosts               []string            `json:"hosts,omitempty"`
	Git                 string              `json:"git,omitempty"`      // read or checkout
	Commands            []string            `json:"commands,omitempty"` // keys of QuackCommands

	Targets        map[string][]string `json:"targets,omitempty"`
	Formatters     []Formatter         `json:"formatters,omitempty"`
	Executables    []string            `json:"executables,omitempty"`
	Programs       map[string][]string `json:"programs,omitempty"`       // with their arguments
	CustomPrograms map[string]string   `json:"customPrograms,omitempty"` // titles, the user types the command
	Accounts       map[string]Account  `json:"accounts,omitempty"`
}

// Account describes how to sign in to a service. The host does all of it, so
// the extension never sees the token.
type Account struct {
	Title        string   `json:"title"`
	Server       string   `json:"server,omitempty"` // the user enters one if it is empty
	WhoAmI       WhoAmI   `json:"whoami,omitzero"`
	APIKey       *APIKey  `json:"apiKey,omitempty"`
	Auth         string   `json:"auth,omitempty"` // bearer, token or private-token
	TokenCommand []string `json:"tokenCommand,omitempty"`
	GitServer    string   `json:"gitServer,omitempty"` // whose login in Git also works here
	Write        bool     `json:"write,omitempty"`
}

// APIKey allows background POSTs to a fixed set of paths using a shared bearer key.
type APIKey struct {
	Post []string `json:"post"`
}

var apiPath = regexp.MustCompile("^/[a-zA-Z0-9._~-]+(/[a-zA-Z0-9._~-]+)*$")

func (v Account) validateKey() error {
	if !hostPattern.MatchString(v.Server) || v.WhoAmI != (WhoAmI{}) || v.Write || v.GitServer != "" || v.TokenCommand != nil || v.Auth != "" {
		return errors.New("apiKey: specify a fixed server without other login options")
	}
	paths := v.APIKey.Post
	if len(paths) == 0 || len(paths) > 8 {
		return errors.New("apiKey.post: supply one to eight exact paths")
	}
	for i, path := range paths {
		if len(path) > 160 || !apiPath.MatchString(path) || strings.Contains(path+"/", "/../") || strings.Contains(path+"/", "/./") || slices.Contains(paths[:i], path) {
			return errors.New("apiKey.post: use distinct absolute paths without queries or dot segments")
		}
	}
	return nil
}

// WhoAmI is a request that tells whose token it is.
type WhoAmI struct {
	Path string `json:"path"`
	Name string `json:"name"` // the field with the name
}

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
	commandPattern = regexp.MustCompile(`^[a-z][a-zA-Z0-9-]*$`)
	hostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	serverPattern  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[1-9][0-9]{0,4})?$`)
	programPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

func ReadManifest(dir string) (*Manifest, error) {
	return readManifest(dir, false)
}

// Existing installs can predate the three-thumbnail gallery. A metadata
// change must not disable their commands or remove the user's active theme.
func ReadInstalledManifest(dir string) (*Manifest, error) {
	return readManifest(dir, true)
}

func readManifest(dir string, installed bool) (*Manifest, error) {
	b, err := localfile.Read(nil, filepath.Join(dir, ManifestName), maxManifestBytes)
	if err == localfile.ErrTooLarge {
		return nil, errors.New(ManifestName + " is over 512 KiB")
	}
	if err != nil {
		return nil, err
	}
	return parseManifest(b, installed)
}

func ParseManifest(b []byte) (*Manifest, error) {
	return parseManifest(b, false)
}

func parseManifest(b []byte, installed bool) (*Manifest, error) {
	if len(b) > maxManifestBytes {
		return nil, errors.New(ManifestName + " is over 512 KiB")
	}
	// Only palettes get extra space. Keep the usual fast path and budget
	// for permissions, commands, snippets and other manifest data.
	if len(b) > 64<<10 {
		var pack struct {
			Themes json.RawMessage `json:"themes"`
		}
		if err := json.Unmarshal(b, &pack); err != nil {
			return nil, err
		}
		if len(b)-len(pack.Themes) > 64<<10 {
			return nil, errors.New(ManifestName + " is over 64 KiB excluding themes")
		}
	}
	m := new(Manifest)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields() // a misspelled permission must not go unnoticed
	if err := dec.Decode(m); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("unexpected data after the manifest")
	}
	return m, m.validate(installed)
}

func oneLine(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
	})
}

func ValidID(s string) bool { return len(s) <= 64 && idPattern.MatchString(s) }

func (m *Manifest) validate(installed bool) error {
	switch {
	case !ValidID(m.ID):
		return fmt.Errorf("id: %q must look like \"publisher.name\", in lowercase", m.ID)
	case !oneLine(m.Name, 40):
		return errors.New("name: must be one line of at most 40 bytes")
	case !versionPattern.MatchString(m.Version):
		return fmt.Errorf("version: %q must look like \"1.0.0\"", m.Version)
	case !Supports(m.API):
		return fmt.Errorf("api: this version of Quack supports API 1 through %d, not %d", API, m.API)
	case len(m.Permissions.Executables) > 0 && m.API < 15:
		return errors.New("permissions.executables requires API 15")
	case (len(m.WebViews) > 0 || len(m.Permissions.Processes) > 0) && (m.API < 7 || m.Main == "" || len(m.WebViews) == 0):
		return errors.New("webviews and interactive processes require API 7, a main file and a WebView")
	case len(m.WebViews) > 20 || len(m.Permissions.Processes) > maxPrograms:
		return errors.New("at most 20 WebViews and 10 interactive processes")
	case m.InlineHints && (m.API < 6 || m.Main == ""):
		return errors.New("inlineHints: requires API 6 and a main file")
	case m.Main == "" && (len(m.LanguageServers)+len(m.Themes)+len(m.Snippets)+len(m.FileAssociations) == 0 || len(m.Commands)+len(m.Views) > 0 || m.Permissions.Digest() != Permissions{}.Digest()):
		return errors.New("main: name the .ts file with the code. Only language servers, themes, snippets and file associations can omit it")
	case m.Main != "" && (!filepath.IsLocal(filepath.FromSlash(m.Main)) || !strings.HasSuffix(m.Main, ".ts")):
		return fmt.Errorf("main: %q must be a .ts file inside the extension", m.Main)
	case m.Main != "" && len(m.Commands)+len(m.Views) == 0 && !m.InlineHints:
		return errors.New("commands: declare a command, a view or inline hints")
	case len(m.Commands) > 100:
		return errors.New("commands: at most 100")
	case len(m.Views) > 20:
		return errors.New("views: at most 20")
	case m.Permissions.Documents != "" && m.Permissions.Documents != "read" && m.Permissions.Documents != "edit":
		return errors.New(`permissions.documents: must be "read" or "edit"`)
	case m.Permissions.Project != "" && m.Permissions.Project != "read":
		return errors.New(`permissions.project: must be "read"`)
	case m.Permissions.Git != "" && m.Permissions.Git != "read" && m.Permissions.Git != "checkout":
		return errors.New(`permissions.git: must be "read" or "checkout"`)
	case len(m.Permissions.Accounts) > 10:
		return errors.New("permissions.accounts: at most 10")
	}
	if m.Author != "" && !oneLine(m.Author, 120) || m.License != "" && !oneLine(m.License, 120) ||
		len(m.Categories) > 10 || slices.ContainsFunc(m.Categories, func(v string) bool { return !oneLine(v, 40) }) {
		return errors.New("invalid author, license or categories")
	}
	imagePath := func(v string) bool {
		return oneLine(v, 255) && filepath.IsLocal(filepath.FromSlash(v)) && !strings.ContainsAny(v, "\\:") && filepath.ToSlash(filepath.Clean(v)) == v
	}
	viewIcon := func(name string) bool {
		return slices.Contains(viewIcons, name) || imagePath(name) && strings.HasSuffix(name, ".png")
	}
	limit := MaxScreenshots
	if installed {
		limit = 6
	}
	if m.Icon != "" && !imagePath(m.Icon) || len(m.Screenshots) > limit || slices.ContainsFunc(m.Screenshots, func(v string) bool { return !imagePath(v) }) {
		return errors.New("use repository paths for the icon and up to three screenshots")
	}
	if len(m.Screenshots) > MaxScreenshots {
		m.Screenshots = m.Screenshots[:MaxScreenshots]
	}
	for id, v := range m.WebViews {
		if v.Icon != "" && (m.API < 16 || !viewIcon(v.Icon)) {
			return fmt.Errorf("webviews.%s.icon: use API 16 and a built-in icon or a relative .png path", id)
		}
		if !commandPattern.MatchString(id) || !oneLine(v.Title, 40) || !imagePath(v.Entry) || !strings.HasSuffix(v.Entry, ".html") {
			return fmt.Errorf("webviews.%s: use an ID, a short title and a relative .html entry", id)
		}
	}
	if err := m.validateStatusBar(); err != nil {
		return err
	}
	for id, entry := range m.Permissions.BackgroundProcesses {
		if m.API < 9 || m.Permissions.Processes[id] == nil || !imagePath(entry) || !strings.HasSuffix(entry, ".ts") {
			return fmt.Errorf("permissions.backgroundProcesses.%s: requires API 9, a declared process and a relative .ts handler", id)
		}
	}
	for id, args := range m.Permissions.Processes {
		if !commandPattern.MatchString(id) {
			return errors.New("invalid interactive process ID")
		}
		if err := checkCommand(args); err != nil {
			return fmt.Errorf("permissions.processes.%s: %w", id, err)
		}
	}
	for id, c := range m.Commands {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("commands.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if !oneLine(c.Title, 80) {
			return fmt.Errorf("commands.%s.title: must be one line of at most 80 bytes", id)
		}
		if err := checkShortcut(c.Shortcut); err != nil {
			return fmt.Errorf("commands.%s.%w", id, err)
		}
	}
	for id, v := range m.Views {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("views.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if !oneLine(v.Title, 40) {
			return fmt.Errorf("views.%s.title: must be one line of at most 40 bytes", id)
		}
		if v.Icon != "" && (m.API < 11 || !viewIcon(v.Icon)) {
			return fmt.Errorf("views.%s.icon: use API 11 and a built-in icon or a relative .png path", id)
		}
		if err := checkShortcut(v.Shortcut); err != nil {
			return fmt.Errorf("views.%s.%w", id, err)
		}
	}
	for _, host := range m.Permissions.Hosts {
		if !hostPattern.MatchString(host) {
			return fmt.Errorf("permissions.hosts: %q must be a lowercase host name without a scheme, port or wildcard", host)
		}
	}
	for i, id := range m.Permissions.Commands {
		if err := m.Permissions.CheckCommand(id); err != nil {
			return fmt.Errorf("permissions.commands: %w", err)
		}
		if slices.Contains(m.Permissions.Commands[:i], id) {
			return fmt.Errorf("permissions.commands: %q is there twice", id)
		}
	}
	if len(m.Permissions.Targets)+len(m.Permissions.Formatters) > 0 {
		if m.API < 2 {
			return errors.New("targets and formatters require api 2")
		}
		if err := m.Permissions.validateTools(); err != nil {
			return err
		}
	}
	if err := m.Permissions.validatePrograms(); err != nil {
		return err
	}
	if err := m.validateContributions(); err != nil {
		return err
	}
	if err := m.validatePacks(); err != nil {
		return err
	}
	if err := m.validateServers(); err != nil {
		return err
	}
	for id, v := range m.Permissions.Accounts {
		if v.APIKey != nil && m.API < 8 {
			return fmt.Errorf("permissions.accounts.%s.apiKey: requires API 8", id)
		}
		if err := v.validate(); err != nil {
			return fmt.Errorf("permissions.accounts.%s.%w", id, err)
		}
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("permissions.accounts.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
	}
	return nil
}

// Git's login for one site must not go to another one, whatever an extension
// asks for.
func sameSite(server, git string) bool {
	if server == "" {
		return git == "{server}"
	}
	return git == server || ValidServer(git) && strings.Contains(git, ".") && strings.HasSuffix(server, "."+git)
}

const maxTokenCommand = 60

// ValidServer reports whether s is a lowercase host name with an optional port.
func ValidServer(s string) bool { return len(s) <= 255 && serverPattern.MatchString(s) }

func (v Account) validate() error {
	switch {
	case !oneLine(v.Title, 40):
		return errors.New("title: must be one line of at most 40 bytes")
	case v.Server != "" && !ValidServer(v.Server):
		return fmt.Errorf("server: %q must be a lowercase host name with an optional port", v.Server)
	case v.APIKey != nil:
		return v.validateKey()
	case !strings.HasPrefix(v.WhoAmI.Path, "/") || strings.ContainsAny(v.WhoAmI.Path, "?#\\ \r\n"):
		return errors.New("whoami.path: must start with a slash and have no query")
	case !oneLine(v.WhoAmI.Name, 40):
		return errors.New("whoami.name: name the field that holds the account name")
	case v.Auth != "" && v.Auth != "bearer" && v.Auth != "token" && v.Auth != "private-token":
		return errors.New(`auth: must be "bearer", "token" or "private-token"`)
	case v.GitServer != "" && !sameSite(v.Server, v.GitServer):
		return errors.New(`gitServer: must be the server, or the end of its name such as "example.com" for "api.example.com". Use "{server}" if the user enters the server`)
	case v.TokenCommand != nil && (len(v.TokenCommand) == 0 || len(v.TokenCommand) > 12 || !programPattern.MatchString(v.TokenCommand[0])):
		return errors.New("tokenCommand: must be a program name without a path and at most 11 arguments")
	}
	for _, arg := range v.TokenCommand {
		if !oneLine(arg, maxTokenCommand) || !visible(arg) || strings.ContainsFunc(arg, unicode.IsSpace) {
			return errors.New("tokenCommand: an argument can't be empty, invisible or have spaces")
		}
	}
	if len(CommandLine(v.TokenCommand)) > maxTokenCommand {
		return fmt.Errorf("tokenCommand: must have at most %d bytes, so that the user sees all of it", maxTokenCommand)
	}
	return nil
}

// Digest changes when the extension asks for something else, so that an
// earlier approval no longer counts.
func (p Permissions) Digest() string {
	p.Executables = slices.Sorted(slices.Values(p.Executables))
	p.Hosts = slices.Clone(p.Hosts)
	slices.Sort(p.Hosts)
	p.Commands = slices.Clone(p.Commands)
	slices.Sort(p.Commands)
	return fmt.Sprintf("%x", sha256.Sum256(Data(p)))[:16]
}

// Describe lists what the user agrees to.
func (p Permissions) Describe() (list []string) {
	if p.Clipboard == "write" {
		list = append(list, "Copy text to the clipboard when you run a command")
	}
	switch p.Documents {
	case "read":
		list = append(list, "Read open documents")
	case "edit":
		list = append(list, "Read and edit open documents")
	}
	if p.Project != "" {
		list = append(list, "Read files in this project")
	}
	if len(p.Commands) > 0 {
		var names []string
		for _, id := range slices.Sorted(slices.Values(p.Commands)) {
			names = append(names, QuackCommands[id])
		}
		list = append(list, "Run commands of Quack: "+strings.Join(names, ", "))
	}
	list = append(list, p.describePrograms()...)
	// One line for each site. Signing in asks which login to use, so
	// commands have their own lines.
	sites, commands, fromGit := []string{}, []string{}, false
	covered := make(map[string]bool)
	for _, id := range slices.Sorted(maps.Keys(p.Accounts)) {
		v := p.Accounts[id]
		if v.APIKey != nil {
			sites = append(sites, "Use your shared "+v.Title+" API key for automatic requests in this project. Charges may apply.")
			if p.Documents != "" {
				sites = append(sites, "Requests may include unsaved code, including untitled drafts")
			}
			for _, path := range v.APIKey.Post {
				sites = append(sites, "POST https://"+v.Server+path)
			}
			continue
		}
		where, does := v.Server, "Read "
		if where == "" {
			where = "a " + v.Title + " server"
		}
		if v.Write {
			does = "Read and change "
			covered[v.Server] = true
		}
		sites = append(sites, does+where+" with your login")
		if v.TokenCommand != nil {
			commands = append(commands, "Run “"+CommandLine(v.TokenCommand)+"” with your full access")
		}
		fromGit = fromGit || v.GitServer != ""
	}
	for _, host := range p.Hosts {
		if !covered[host] {
			list = append(list, "Connect to "+host)
		}
	}
	list = append(append(list, sites...), commands...)
	if fromGit {
		list = append(list, "Use the login that Git has for the same site")
	}
	switch p.Git {
	case "read":
		list = append(list, "Read the names of branches and remotes")
	case "checkout":
		list = append(list, "Read, fetch and switch branches, and show the push review")
	}
	return list
}
