# Package recipes

Update these after a release is published. Its checksums aren't public while it is a draft.

```sh
packaging/update.py 0.15.0
```

This sets the version and checksums in every recipe. If you change anything else in `PKGBUILD`, regenerate `.SRCINFO` on Arch with `makepkg --printsrcinfo > .SRCINFO` and raise `pkgrel`.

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

Create a public `QuackEditor/scoop-bucket` repository from the [bucket template](https://github.com/ScoopInstaller/BucketTemplate) and copy `scoop/quack.json` into its `bucket` folder. The template's Excavator workflow can then follow new releases by itself.

```powershell
scoop bucket add quack https://github.com/QuackEditor/scoop-bucket
scoop install quack/quack
```

To test the recipe on Windows before publishing it, run `scoop install .\packaging\scoop\quack.json` from this repository.
