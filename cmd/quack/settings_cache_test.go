package main

import (
	"image"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/basicfont"
)

func isolatedAvatarCache(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, home)
	}
	dir, err := avatarCacheDir()
	must(t, err)
	if rel, err := filepath.Rel(home, dir); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("expected an isolated cache directory")
	}
	return dir
}

func waitForCacheClear(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.clearingCaches != nil && time.Now().Before(deadline) {
		a.pollClearCaches()
		time.Sleep(time.Millisecond)
	}
	if a.clearingCaches != nil || !a.paint {
		t.Fatal("cache cleanup did not finish and request a repaint")
	}
}

func TestSettingsClearCaches(t *testing.T) {
	dir := isolatedAvatarCache(t)
	must(t, os.MkdirAll(dir, 0700))
	// The parent may hold settings, session data or installed executables.
	keep := filepath.Join(filepath.Dir(dir), "settings.json")
	must(t, os.WriteFile(keep, []byte("keep"), 0600))

	a := scrollApp()
	a.Font = a.prefs.FontSize
	a.prefs.GitAvatars = avatarRemote
	a.settings = &settingsPage{focus: clearCaches}
	a.history = &gitHistory{selected: 7}
	history, prefs := a.history, a.prefs
	d := a.session.doc()
	d.typeText("unsaved", false)
	root, undo := d.root, len(d.undo)
	d.syntax, d.symbols = &syntaxCache{}, &symbolCache{}
	a.minimap.doc = d

	const email = "42+test@users.noreply.github.com"
	id := strings.Repeat("a", 40)
	old := image.NewNRGBA(image.Rect(0, 0, avatarPixels, avatarPixels))
	expires := time.Now().Add(time.Hour)
	a.avatars.start(a.root)
	defer a.avatars.stop()
	resolver := a.avatars.resolver
	writeAvatarFixture(t, resolver.cachePath(email), avatarRecord{URL: githubAvatar(email), Pixels: old.Pix, Expires: expires})
	writeAvatarFixture(t, resolver.cachePath("miss"), avatarRecord{Expires: expires})
	a.avatars.entries[email] = &avatarEntry{img: old, expires: expires}
	a.avatarTiles = map[avatarTile]box{{old, avatarSize}: {w: avatarSize}}
	a.avatars.badges = map[avatarAuthor]avatarBadge{{"Test", email}: {}}

	// Finish a cancelled request after the cache is gone.
	started, release := make(chan struct{}), make(chan struct{})
	data := avatarFixture(t)
	resolver.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		close(started)
		<-release
		return avatarReply(200, data), nil
	})
	a.avatars.lookup(a.root, "123+other@users.noreply.github.com", id)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	ctx, results := a.avatars.ctx, a.avatars.results
	a.settingsKey(event{key: "Return"})
	if ctx.Err() == nil || a.avatars.entries != nil || a.avatars.badges != nil || len(a.avatarTiles) != 0 ||
		d.syntax != nil || d.symbols != nil || a.minimap.doc != nil {
		t.Fatal("cached state survived the action")
	}
	pending := a.clearingCaches
	a.changeSetting(clearCaches)
	if pending == nil || a.clearingCaches != pending {
		t.Fatal("overlapping cache clears")
	}
	a.paint = false
	waitForCacheClear(t, a)
	if !a.settings.cachesCleared || a.settings.cacheProblem != "" || a.prefs != prefs ||
		a.history != history || a.history.selected != 7 || d.root != root || !d.dirty() || len(d.undo) != undo {
		t.Fatal("clearing caches changed preferences, history or draft")
	}
	close(release)
	select {
	case <-results:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled worker did not finish")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("positive, negative or late result persisted", err)
	}
	if b, err := os.ReadFile(keep); err != nil || string(b) != "keep" {
		t.Fatal("removed unrelated data")
	}

	// The next visible row must fetch the author again without reopening history.
	a.toggleSettings()
	prepareStatusPainter(a)
	a.disks[avatarSize/2] = box{w: avatarSize, h: avatarSize}
	a.avatarFace = face{basicfont.Face7x13, a.small.glyphs}
	a.avatars.start(a.root)
	calls := 0
	a.avatars.resolver.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return avatarReply(200, data), nil
	})
	a.drawAvatar(30, 60, 22, "Test", email, id)
	deadline := time.Now().Add(5 * time.Second)
	for a.avatars.pending != 0 && time.Now().Before(deadline) {
		a.pollAvatars()
		time.Sleep(time.Millisecond)
	}
	if a.avatars.pending != 0 || calls != 1 || a.avatars.entries[email] == nil || a.avatars.entries[email].img == nil || readAvatar(resolver.cachePath(email)).image() == nil {
		t.Fatal("visible author did not refresh")
	}
}

func TestSettingsClearCachesReturnEarly(t *testing.T) {
	isolatedAvatarCache(t)
	a := scrollApp()
	a.Font = a.prefs.FontSize
	a.prefs.GitAvatars = avatarRemote
	a.settings = &settingsPage{}
	a.changeSetting(clearCaches)
	a.toggleSettings()
	prepareStatusPainter(a)
	a.disks[avatarSize/2] = box{w: avatarSize, h: avatarSize}
	a.avatarFace = face{basicfont.Face7x13, a.small.glyphs}
	draw := func() { a.drawAvatar(30, 60, 22, "Test", "42+test@users.noreply.github.com", strings.Repeat("a", 40)) }
	draw()
	if a.avatars.ctx != nil {
		t.Fatal("looked up an avatar before cleanup completed")
	}
	a.paint = false
	waitForCacheClear(t, a)
	for _, mode := range []string{avatarLocal, avatarOff} {
		a.prefs.GitAvatars = mode
		draw()
		if a.avatars.ctx != nil {
			t.Fatal("started a remote lookup in", mode)
		}
	}
}
