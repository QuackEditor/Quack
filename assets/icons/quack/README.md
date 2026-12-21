# Quack · Amber

Use `quack.svg` for the transparent editor icon. These are ready-to-use exports. Packaging paths below are relative to `assets/icons/quack/`.

| Target | File or directory | Usage |
| --- | --- | --- |
| macOS | `macos/quack.icns` | Bundle icon with ten 1× and 2× representations on graphite. |
| Xcode | `macos/AppIcon.appiconset/` | Copy into an asset catalog if you use Xcode. The separate `macos/Quack.iconset/` is for iconutil. |
| Windows | `windows/quack.ico` | Executable, installer and shortcuts. Includes 15 sizes from 16 to 256 px. |
| MSIX | `windows/msix/Assets/` | Scale variants for square, wide and Store logos, plus regular and unplated target sizes. Use the base names in the package manifest, such as `Assets\Square44x44Logo.png`. |
| Linux | `linux/hicolor/` | Install the contents in `share/icons/hicolor/` and set `Icon=quack` in the desktop entry. Includes 1×, 2×, scalable and symbolic icons. |
| Single PNG | `linux/quack.png` | Transparent 1024 × 1024 master. For a 512 px build asset use `linux/hicolor/512x512/apps/quack.png`. |
| Editor | `in-app/` | The welcome screen uses the softer yellow and coral palette. The wordmark has the Gluten letters outlined. |
| Web | `web/` | Browser and pinned tabs, Apple touch icons, plus regular and maskable PWA icons. |

## Website

Copy the contents of `web/` into the public site root and add the following tags to the document head. If the site already has a manifest, merge the `icons` entries and keep its existing launch URL and settings. For subdirectory deployment, adjust the root-relative links.

```html
<link rel="icon" href="/favicon.ico" sizes="16x16 32x32 48x48">
<link rel="icon" href="/favicon-32x32.png" type="image/png" sizes="32x32">
<link rel="icon" href="/favicon.svg" type="image/svg+xml" sizes="any">
<link rel="apple-touch-icon" href="/apple-touch-icon.png" sizes="180x180">
<link rel="mask-icon" href="/safari-pinned-tab.svg" color="#FFB21B">
<link rel="manifest" href="/site.webmanifest">
<meta name="theme-color" content="#1b1b18">
```

## Regenerating the icons

The standalone generator uses Node.js 20.9 or later and `sharp` 0.35.6. If sharp is available, run this from the project root.

```sh
node assets/icons/quack/generate.cjs
```

To keep sharp outside the project's dependencies, use a temporary install on Linux or macOS.

```sh
tool_dir="$(mktemp -d)"
npm install --prefix "$tool_dir" --no-save --no-package-lock sharp@0.35.6
NODE_PATH="$tool_dir/node_modules" node assets/icons/quack/generate.cjs
```

Edit `quack.svg` and `macos/quack.svg` together if the silhouette changes. The generator uses the duck and bill clipping paths for monochrome artwork and the graphite gradient for full-bleed icons. It overwrites generated assets in this directory only. The welcome SVG and wordmark SVG are separate source artwork.
