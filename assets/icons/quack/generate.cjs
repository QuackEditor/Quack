'use strict'

// Run with Node.js >= 20.9 and sharp 0.35.6. No build-time dependency for the editor.
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const sharp = require('sharp')

const read = file => fs.readFileSync(path.join(__dirname, file), 'utf8')
function write(file, data) {
  const target = path.join(__dirname, file)
  fs.mkdirSync(path.dirname(target), { recursive: true })
  fs.writeFileSync(target, data)
}
const json = (file, data) => write(file, JSON.stringify(data, null, 2) + '\n')
const mark = read('quack.svg')
const mac = read('macos/quack.svg')
const ink = mark.slice(mark.indexOf('<defs>'), mark.lastIndexOf('</svg>'))
const graphite = mac.match(/<linearGradient id="slate".*?<\/linearGradient>/)[0]
const svgStart = '<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">'

function silhouette(color) {
  const paths = [...mark.matchAll(/<clipPath id="(?:duck|bill)-outline"><path [^>]*?d="([^"]+)"/g)]
  assert.equal(paths.length, 2, 'Expected the duck and bill clipping paths')
  return svgStart + '\n  <g transform="translate(39 15)" fill="' + color + '" fill-rule="evenodd">\n' +
    paths.map(m => '    <path d="' + m[1] + '"/>\n').join('') + '  </g>\n</svg>\n'
}

// Full-bleed background for devices that apply their own mask.
function plated(scale, background = true) {
  const base = '<defs>' + graphite + '</defs><rect width="1024" height="1024" fill="url(#slate)"/>'
  return svgStart + (background ? base : '') + '<g transform="translate(512 512) scale(' +
    scale + ') translate(-473 -497)">' + ink + '</g></svg>'
}

const pngOptions = { compressionLevel: 9 }
function raster(svg, opaque = false) {
  const cache = new Map()
  return size => {
    if (!cache.has(size)) {
      const image = sharp(Buffer.from(svg), { density: 288 }).resize(size, size, { kernel: 'lanczos3' })
      cache.set(size, (opaque ? image.removeAlpha() : image.ensureAlpha()).png(pngOptions).toBuffer())
    }
    return cache.get(size)
  }
}
const duck = raster(mark)
const tile = raster(mac)

// An ICNS chunk's length includes the four-byte type and four-byte length.
function chunk(type, payload) {
  const header = Buffer.alloc(8)
  header.write(type, 0, 'ascii')
  header.writeUInt32BE(payload.length + 8, 4)
  return Buffer.concat([header, payload])
}

async function macOS() {
  const records = []
  const images = []
  const types = [[16, 'icp4', 'ic11'], [32, 'icp5', 'ic12'], [128, 'ic07', 'ic13'],
    [256, 'ic08', 'ic14'], [512, 'ic09', 'ic10']]
  for (const [points, small, retina] of types) {
    for (const scale of [1, 2]) {
      const size = points + 'x' + points
      const filename = 'icon_' + size + (scale === 2 ? '@2x' : '') + '.png'
      const png = await tile(points * scale)
      write('macos/Quack.iconset/' + filename, png)
      write('macos/AppIcon.appiconset/' + filename, png)
      images.push({ idiom: 'mac', size, scale: scale + 'x', filename })
      records.push(chunk(scale === 1 ? small : retina, png))
    }
  }
  json('macos/AppIcon.appiconset/Contents.json', { images, info: { author: 'xcode', version: 1 } })
  write('macos/quack.icns', chunk('icns', Buffer.concat(records)))
}

// 32-bit Windows DIB. Color rows are bottom up, followed by a DWORD-aligned
// one-bit AND mask. Preserve smooth fractional alpha for modern clients.
async function dib(png, n) {
  const rgba = await sharp(png).ensureAlpha().raw().toBuffer()
  const row = 4 * Math.ceil(n / 32)
  const mask = 40 + n * n * 4
  const out = Buffer.alloc(mask + row * n)
  out.writeUInt32LE(40, 0)
  out.writeInt32LE(n, 4)
  out.writeInt32LE(n * 2, 8)
  out.writeUInt16LE(1, 12)
  out.writeUInt16LE(32, 14)
  out.writeUInt32LE(n * n * 4, 20)
  for (let y = 0; y < n; y++) {
    for (let x = 0; x < n; x++) {
      const i = ((n - 1 - y) * n + x) * 4
      const j = 40 + (y * n + x) * 4
      out[j] = rgba[i + 2]
      out[j + 1] = rgba[i + 1]
      out[j + 2] = rgba[i]
      out[j + 3] = rgba[i + 3]
      if (!rgba[i + 3]) out[mask + row * y + (x >> 3)] |= 128 >> (x & 7)
    }
  }
  return out
}

async function ico(sizes) {
  const header = Buffer.alloc(6 + 16 * sizes.length)
  header.writeUInt16LE(1, 2)
  header.writeUInt16LE(sizes.length, 4)
  let offset = header.length
  const frames = []
  for (const [i, n] of sizes.entries()) {
    const png = await duck(n)
    const frame = n === 256 ? png : await dib(png, n)
    const entry = 6 + 16 * i
    header[entry] = header[entry + 1] = n === 256 ? 0 : n
    header.writeUInt16LE(1, entry + 4)
    header.writeUInt16LE(32, entry + 6)
    header.writeUInt32LE(frame.length, entry + 8)
    header.writeUInt32LE(offset, entry + 12)
    frames.push(frame)
    offset += frame.length
  }
  return Buffer.concat([header, ...frames])
}

async function windows() {
  const sizes = [16, 20, 24, 30, 32, 36, 40, 48, 60, 64, 72, 80, 96, 128, 256]
  write('windows/quack.ico', await ico(sizes))
  const assets = 'windows/msix/Assets/'
  for (const n of sizes) {
    const png = await duck(n)
    const prefix = assets + 'Square44x44Logo.targetsize-' + n
    write(prefix + '.png', png)
    write(prefix + '_altform-unplated.png', png)
  }
  for (const scale of [100, 125, 150, 200, 250, 300, 400]) {
    const scaleToPixels = v => Math.round(v * scale / 100)
    for (const base of [44, 71, 150, 310, 50]) {
      const name = base === 50 ? 'StoreLogo' : 'Square' + base + 'x' + base + 'Logo'
      const n = scaleToPixels(base)
      write(assets + name + '.scale-' + scale + '.png', await duck(n))
    }
    const width = scaleToPixels(310)
    const height = scaleToPixels(150)
    const wide = await sharp({ create: { width, height, channels: 4, background: '#00000000' } })
      .composite([{ input: await duck(height), gravity: 'center' }]).png(pngOptions).toBuffer()
    write(assets + 'Wide310x150Logo.scale-' + scale + '.png', wide)
  }
}

async function linux() {
  const hicolor = 'linux/hicolor/'
  for (const n of [16, 22, 24, 32, 36, 48, 64, 72, 96, 128, 192, 256, 512]) {
    const dir = hicolor + n + 'x' + n
    write(dir + '/apps/quack.png', await duck(n))
    write(dir + '@2/apps/quack.png', await duck(2 * n))
  }
  write(hicolor + 'scalable/apps/quack.svg', mark)
  write(hicolor + 'symbolic/apps/quack-symbolic.svg', silhouette('#2e3436'))
  write('linux/quack.png', await duck(1024))
}

async function web() {
  write('web/favicon.svg', mark)
  write('web/favicon.ico', await ico([16, 32, 48]))
  for (const n of [16, 32, 48, 96]) write('web/favicon-' + n + 'x' + n + '.png', await duck(n))
  write('web/safari-pinned-tab.svg', silhouette('#000000'))
  const touch = raster(plated(0.82), true)
  for (const n of [120, 152, 167, 180]) {
    const data = await touch(n)
    write('web/apple-touch-icon-' + n + 'x' + n + '.png', data)
    if (n === 180) write('web/apple-touch-icon.png', data)
  }

  const scale = 0.65
  const safe = raster(plated(scale), true)
  const alpha = await sharp(Buffer.from(plated(scale, false))).extractChannel('alpha').raw().toBuffer()
  for (let i = 0; i < alpha.length; i++) {
    if (alpha[i]) assert(Math.hypot((i % 1024) - 511.5, (i >> 10) - 511.5) <= 409.6, 'Maskable artwork exceeds safe zone')
  }
  const icons = []
  for (const [purpose, prefix, source] of [['any', 'icon', duck], ['maskable', 'maskable', safe]]) {
    for (const n of [192, 512]) {
      const src = prefix + '-' + n + '.png'
      icons.push({ src, sizes: n + 'x' + n, type: 'image/png', purpose })
      write('web/' + src, await source(n))
    }
  }
  json('web/site.webmanifest', { name: 'Quack', short_name: 'Quack', start_url: './',
    display: 'standalone', background_color: '#282922', theme_color: '#1b1b18', icons })
}

async function main() {
  await macOS()
  await windows()
  await linux()
  await web()
  // The editor's atlas caps this logo at 511 device pixels.
  write('in-app/welcome.png', await raster(read('in-app/welcome.svg'))(512))
  console.log('Quack icons generated in ' + __dirname)
}
main().catch(error => { console.error(error); process.exitCode = 1 })
