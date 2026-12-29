# Package recipes

After the [release workflow](../.github/workflows/release.yml) publishes a release, it updates the website and opens a pull request for these recipes. It runs **Tests** directly on the recipe branch and enables auto-merge. The repository needs **Allow GitHub Actions to create and approve pull requests** enabled in Actions settings.

Pull requests that change only `aur/PKGBUILD`, `aur/.SRCINFO` or `scoop/quack.json` skip the usual pull request trigger so GitHub won't hold a duplicate run for approval. For a manual recipe-only change in this repository, run `gh workflow run tests.yml --ref <branch>` after each push. The required **Linux x64** check still applies.

For a release you publish by hand, run the scripts yourself. The checksums aren't public while it is a draft.

```sh
packaging/update.py 0.15.0
packaging/update_site.py 0.15.0 path/to/gh-pages-checkout
```

`update_site.py` changes the versions in `index.html` and the date in `sitemap.xml`. Add new download targets by hand. `update.py` sets the version and checksums in every recipe. If you change anything else in `PKGBUILD`, regenerate `.SRCINFO` on Arch with `makepkg --printsrcinfo > .SRCINFO` and raise `pkgrel`.

Every package includes `quack`, `quack-lsp` for language servers and `quack-ext` for extensions and HTTPS downloads. Install the matching `quack-ext` beside `quack`. Downloads use only that copy, since requests can include Git credentials. `quack-lsp` can also be on `PATH`. [The packaging script](../.github/gui/package.py) builds an extension with the finished `quack-ext` on each target, so a broken one stops the release.

Linux packages also include `quack-webview`. It must be executable beside `quack`. The release build uses `make quack-webview` with the GLib development headers and checks the finished archive. WebKit downloads on demand. The AUR recipe also handles older archives that lack `quack-ext` or `quack-webview`.

The Linux archive and DEB carry [the WebView AppArmor profile](quack-webview.apparmor). The DEB's [maintainer script](webview-apparmor.sh) manages a link in `/etc/apparmor.d` on Ubuntu 24.04. Test policy changes in a VM with the default namespace restrictions. See [WebViews on Ubuntu](../docs/guide.md#webviews-on-ubuntu).

## deb and rpm

Every release includes these for x86-64 and ARM64, so there is nothing to publish by hand. `.github/gui/package.py` builds them from `nfpm.yaml` using the same files as the Linux archive. The packages aren't signed.

`test.sh` installs them in clean Ubuntu, Debian, Fedora and openSUSE containers. CI leaves out openSUSE because its mirrors can be slow, so test it by hand after changing `nfpm.yaml`. Name one or more to test only those. Each needs up to 1 GB of disk space while it runs.

```sh
packaging/test.sh dist/quack-linux-amd64 debian-13 fedora
```

## AUR

The package is `quack-editor-bin`, because `quack` on the AUR is an Emacs package. It uses Arch's SDL3 instead of the bundled copy.

Publishing needs an [AUR account](https://aur.archlinux.org/register) with your SSH key. Clone the AUR repository beside this one. The first push creates the package.

```sh
git -c init.defaultBranch=master clone ssh://aur@aur.archlinux.org/quack-editor-bin.git ../quack-editor-bin
cp packaging/aur/PKGBUILD packaging/aur/.SRCINFO ../quack-editor-bin/
cd ../quack-editor-bin
git add PKGBUILD .SRCINFO
git commit -m "Update to 0.15.0"
git push origin master
```

Arch users can then install it with an AUR helper, such as `yay -S quack-editor-bin`.

## Scoop

[QuackEditor/scoop-bucket](https://github.com/QuackEditor/scoop-bucket) serves `scoop/quack.json`. Its Excavator workflow looks for new releases every four hours and updates the version and checksums there. If you change anything else in the manifest, copy it to the bucket's `bucket/quack.json` and push. The bucket's Install workflow then installs it on x64 and ARM64 Windows.

To test the recipe on Windows before publishing it, run `scoop install .\packaging\scoop\quack.json` from this repository.
