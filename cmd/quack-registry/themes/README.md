# Quack themes

[Quack Themes](https://quackeditor.com/themes/) is published together with the
[extensions directory](https://quackeditor.com/extensions/) by the
[site workflow](../../../.github/workflows/extensions.yml).

## Local preview

From the repository root, use a temporary Pages checkout and a local copy of
the extensions documentation. The site command replaces the generated
`extensions/` and `themes/` directories in that checkout.

```sh
pages=$(mktemp -d)
git worktree add --detach "$pages" origin/gh-pages
go run ./cmd/quack-registry site "$pages" https://quackeditor.github.io/extensions/images ../extensions/docs < "$pages/extensions/registry.json"
python3 cmd/quack-registry/themes/generate.py "$pages"
python3 -m http.server 8080 --bind 127.0.0.1 --directory "$pages"
```

Open [the local gallery](http://127.0.0.1:8080/themes/).

## How it works

The site command renders the shared navigation and copies the gallery assets.
The Python generator reads the same registry snapshot as the directory and
checks the manifests of all published API 3+ extensions at their listed
commits. This includes packs without a Themes category. No extension code runs.

The generator applies theme overrides to Quack’s built-in palettes and includes
the [Plenty Themes credits](https://github.com/QuackEditor/quack-ext-plenty-themes/blob/main/CREDITS.md)
in creator search. The editor source, duck logo and palettes come from this
checkout. The homepage supplies the wordmark, Nunito, CSS and pond animation.

- `site/editor.js` and `site/screens.js` paint the project, search and replace, Git review and appearance screens in Canvas 2D. They use a 1200 × 800 Linux layout, a shared Go document, and sample project and history data. The browser paints nearby cards and releases their backing stores as they leave the viewport.
- Each open preview keeps a full canvas for zoom and a smaller copy for the fitted view. Panning moves the full canvas with a CSS transform. The viewer discards both canvases when you close it.
- Favorites stay in the browser. The URL records gallery filters, screen and comparison selections. Press `/` to search. In a single preview, use left and right to switch themes. Up and down change screens. Click to zoom, then move the pointer over a preview to pan all comparisons together. On touchscreens, drag to pan. Click or tap again to zoom out.

## Credits

The layout takes inspiration from the [Pugleaf gallery](https://quack.pugleaf.net/themes/).
Quack’s source and website assets are [MIT licensed](../../../LICENSE). The canvas uses Latin subsets of [Fira Code](site/fonts/FiraCode-LICENSE.txt) and [DejaVu Sans](site/fonts/DejaVuSans-LICENSE.txt).
Each extension’s source, version and license are available through its collection link.
