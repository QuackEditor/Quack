import { appearance, results, changes, findBar } from './screens.js'

// Logical pixels in a 1200 x 800 Quack project at 100%, 16 px interface
// and code, 150% line height, 27% sidebar and half-height branch panel.
export const screens = ['Editor', 'Search & replace', 'Git review', 'Appearance']
const before = new Map([
  [10, tokenize('    t := amount')],
  [12, tokenize('        a, b := c >> shift, other >> shift')],
  [13, tokenize('        return a + b')],
  [20, tokenize('    r = min(r, b.w/2, b.h/2)')],
])
const duck = new Image()
duck.src = 'duck.svg'
let lines, minimap, builtins, cellScale, duckShadow

export async function prepare(catalog) {
  lines = catalog.source.replaceAll('\t', '    ').split('\n').map(tokenize)
  minimap = mapPaths(lines)
  builtins = catalog.themes.filter(t => t.id.startsWith('built/'))
  const [x, y, w, h] = catalog.duckOutline.viewBox
  duckShadow = new Path2D()
  duckShadow.addPath(new Path2D(catalog.duckOutline.path),
    new DOMMatrix().translate(10, 6).scale(32/w, 32/h).translate(-x, -y))
  await Promise.all([duck.decode(), document.fonts.load('16px Code'), document.fonts.load('16px Interface')])
  const ctx = buffer.getContext('2d', {alpha: false})
  ctx.font = '16px Code, monospace'
  cellScale = 10 / ctx.measureText('M').width
}

// Match Quack's lightBackground threshold and coloredLogo's teal.mix(fg, 140).
function shadowColor({bg, teal, fg}) {
  const rgb = hex => hex.slice(1).match(/../g).map(pair => parseInt(pair, 16))
  const [r, g, b] = rgb(bg)
  if (299*r + 587*g + 114*b <= 160000) return
  const text = rgb(fg)
  const mix = rgb(teal).map((v, i) => Math.round((115*v + 140*text[i]) / 255))
  return `rgb(${mix.join(',')})`
}

// Tokenize the single shared Go document once. Each run names a palette
// slot, so a repaint uses the same colors in both the text and minimap.
function tokenize(line) {
  const tokens = []
  for (const {0: word, index} of line.matchAll(/\/\/.*|"(?:\\.|[^"\\])*"|\w+|[:=+\-*/<>&|!]+|[^\s]/g)) {
    let slot = 'fg'
    if (word.startsWith('//')) slot = 'muted'
    else if (word[0] === '"') slot = 'green'
    else if (/^(package|import|var|const|type|func|if|else|for|range|return|switch|case|break)$/.test(word)) slot = 'purple'
    else if (/^\d/.test(word)) slot = 'gold'
    else if (/^(ink|painter|int|uint\d*|float\d+|bool|box|byte|scale|nil|true|false)$|^[:=+\-*/<>&|!]/.test(word)) slot = 'teal'
    else if (/^[a-zA-Z]/.test(word) && line[index + word.length] === '(') slot = 'function'
    else if (/^[.,(){}[\]]$/.test(word)) slot = 'dim'
    tokens.push({ word, index, slot })
  }
  return tokens
}

function mapPaths(lines) {
  const paths = {}
  lines.forEach((tokens, i) => {
    for (const {word, index, slot} of tokens) {
      const path = paths[slot] ??= new Path2D()
      for (let j = 0; j < word.length; j++) {
        if (word[j] !== ' ') path.rect(1102 + index + j, 42 + i * 730 / lines.length, .85, 1.2)
      }
    }
  })
  return paths
}

const commits = [
  [0, '3m', '5e82272', 'main', 'Tune tab lighting'],
  [0, '9m', '2f962d2', '', 'Merge branch colors'],
  [1, '12m', '96cbced', 'colors', 'Mix in RGB'],
  [1, '18m', '3cce254', '', 'Adjust dark palettes'],
  [0, '21m', '78d651a', '', 'Paint rounded tabs'],
  [2, '25m', '027cda4', 'tabs', 'Soften edges'],
  [1, '30m', 'fef125a', '', 'Tint the active line'],
  [2, '36m', 'aad0055', '', 'Share disk cache'],
  [1, '48m', 'db934f6', '', 'Update Nord'],
  [0, '1h', '051a1a0', '', 'Polish the sidebar'],
  [0, '1h', 'e551b39', '', 'Merge minimap'],
  [3, '1h', '14e36c7', 'map', 'Align strokes'],
  [3, '2h', 'e8eecaf', '', 'Improve map contrast'],
  [0, '2h', '1de78df', 'v0.53.0', 'Release'],
  [0, '3h', '7812cb6', '', 'Reduce redraws'],
]
const files = [
  ['assets', 0, '›'], ['cmd', 0, '⌄'], ['quack', 1, '⌄'],
  ['app.go', 2], ['git_history.go', 2], ['minimap.go', 2], ['paint.go', 2],
  ['status.go', 2], ['surfaces.go', 2, 'M'], ['surfaces_test.go', 2, 'A'],
  ['tabs.go', 2], ['themes.go', 2, 'M'], ['ui.go', 2], ['internal', 0, '›'],
]

class Painter {
  constructor(ctx, theme) {
    this.ctx = ctx
    this.c = theme.colors
    this.theme = theme
    this.builtins = builtins
  }

  fill(x, y, w, h, color, radius = 0) {
    const g = this.ctx
    g.fillStyle = color
    if (!radius) return g.fillRect(x, y, w, h)
    g.beginPath()
    g.roundRect(x, y, w, h, radius)
    g.fill()
  }

  gradient(y, h, a, b) {
    const gradient = this.ctx.createLinearGradient(0, y, 0, y + h)
    gradient.addColorStop(0, a)
    gradient.addColorStop(1, b)
    return gradient
  }

  path(d, color, width = 1.5) {
    const g = this.ctx
    g.strokeStyle = color
    g.lineWidth = width
    g.lineJoin = g.lineCap = 'round'
    g.stroke(new Path2D(d))
  }

  label(text, x, y, color = this.c.fg, size = 16, align = 'left', limit = Infinity) {
    const g = this.ctx
    g.font = size + 'px Interface, sans-serif'
    g.fillStyle = color
    g.textAlign = align
    let value = text
    if (limit < Infinity && g.measureText(text).width > limit) {
      while (value && g.measureText(value + '…').width > limit) value = value.slice(0, -1)
      value += '…'
    }
    g.fillText(value, x, y)
    return g.measureText(value).width
  }

  code(text, x, y, color) {
    const g = this.ctx
    g.save()
    g.fillStyle = color
    g.font = '16px Code, monospace'
    g.textAlign = 'left'
    g.translate(x, y)
    g.scale(cellScale, 1)
    g.fillText(text, 0, 0)
    g.restore()
  }

  clip(x, y, w, h, draw) {
    const g = this.ctx
    g.save()
    g.beginPath()
    g.rect(x, y, w, h)
    g.clip()
    draw()
    g.restore()
  }

  search(x, y, color = this.c.dim) {
    this.path('M' + (x+5) + ' ' + y + 'a5 5 0 1 1-10 0a5 5 0 1 1 10 0m-1 4 5 5', color)
  }

  settingsIcon(x, y) {
    const g = this.ctx
    g.save()
    g.translate(x, y)
    this.path('M-2-5 0-7 2-5 5-5 6-2 5 0 6 3 4 5 2 5 0 7 -2 5 -5 5 -6 2 -5 0 -6-3 -4-5Z M-2 0a2 2 0 1 1 4 0a2 2 0 1 1-4 0', this.c.dim, 1)
    g.restore()
  }

  chrome() {
    const c = this.c
    this.fill(0, 0, 1200, 42, c.top)
    const shadow = shadowColor(c)
    if (shadow) {
      this.ctx.fillStyle = shadow
      this.ctx.fill(duckShadow)
    }
    this.ctx.drawImage(duck, 9, 5, 32, 32)
    this.fill(49, 11, 1, 20, c.border)
    this.settingsIcon(1060, 21)
    this.path('M1095 24.5h11M1135.5 16.5h10v10h-10z', c.dim, 1)
    this.path('M1175 16l10 10m0-10-10 10', c.dim)
    this.fill(0, 41, 1200, 1, c.border)
  }

  tab(x, w, name, selected, symbol = 'GO', modified = false) {
    const {ctx: g, c} = this
    const base = selected ? c.bg : c.pane
    const edge = selected ? c.blue : c.fg
    g.save()
    g.translate(x, 0)
    const shape = 'M0 41.5q3 0 4-4L12 10q1-4.5 6-4.5H' + (w - 18) + 'q5 0 6 4.5l8 27.5q1 4 4 4'
    g.fillStyle = base
    g.fill(new Path2D(shape))
    g.fillStyle = this.gradient(5, 34, edge + (selected ? '2d' : '13'), edge + '00')
    g.fill(new Path2D(shape))
    this.path(shape, edge + (selected ? '64' : '23'), 1)
    if (selected) {
      this.fill(16, 5, w-32, 2, edge, 1)
      this.fill(3, 41, w-6, 1, base)
    }
    if (symbol instanceof Path2D) this.path(symbol, c.dim)
    else this.label(symbol, 19, 27, symbol === 'GO' ? c.teal : c.dim, 12)
    this.label(name, symbol === 'GO' ? 44 : 39, 28, modified ? c.gitChanged : selected ? c.fg : c.dim)
    if (modified) this.label('M', w-44, 27, c.gitChanged, 12)
    if (symbol === 'GO') this.path('M' + (w-27) + ' 19l8 8m0-8-8 8', c.dim)
    g.restore()
  }

  tree() {
    const c = this.c
    this.clip(0, 42, 323, 365, () => {
      files.forEach(([name, depth, mark], i) => {
        const y = 60 + i * 27, x = 12 + depth * 16
        const color = mark === 'M' ? c.gitChanged : mark === 'A' ? c.gitNew : c.fg
        if (name === 'surfaces.go') {
          this.fill(0, y - 13, 323, 27, c.active)
          this.fill(0, y - 13, 2, 27, c.blue)
        }
        if (name.endsWith('.go')) this.label('GO', x, y+4, c.teal, 12)
        else this.path('M' + (x+5) + ' ' + y + (mark === '›' ? 'm0-4 4 4-4 4' : 'm-2-2 4 4 4-4'), c.dim)
        this.label(name, x+24, y+5, color)
        if (mark === 'A' || mark === 'M') {
          this.label(mark, 303, y+4, color, 12, 'center')
          this.path('M271 ' + y + 'h10m-5-5v10', c.dim, 1)
        }
      })
    })
    this.scrollbar(314, 42, 365, 58)
  }

  scrollbar(x, y, h, thumb) {
    this.fill(x+1, y+11, 5, thumb, this.c.fg + '58', 3)
    this.path('M' + x + ' ' + (y+6) + 'l3-3 3 3m-6 ' + (h-13) + 'l3 3 3-3', this.c.dim, 1)
  }

  graph() {
    const c = this.c
    const colors = [c.blue, c.teal, c.purple, c.gold, c.green, c.red]
    this.fill(0, 407, 323, 23, c.top)
    this.fill(0, 407, 323, 1, c.border)
    this.settingsIcon(16, 418)
    this.label('128 commits · Local refs', 34, 422, c.dim, 12)
    this.label('HEAD → main', 290, 422, c.fg, 12, 'right')
    this.search(306, 417)
    this.fill(0, 434, 312, 23, c.active)
    this.fill(0, 434, 2, 23, c.blue)
    this.scrollbar(314, 430, 342, 40)
    this.clip(0, 430, 312, 342, () => {
      this.fill(42, 445, 2, 330, c.blue)
      // Same 11px lane stride, 1.8px pen and .62 cubic bend as git_history_view.go.
      for (const [lane, start, end] of [[1,1,13], [2,4,13], [3,10,13]]) {
        const x = 43 + lane * 11, y = 445 + 23 * start, to = 445 + 23 * end
        this.path('M43 ' + y + 'C43 ' + (y+14) + ' ' + x + ' ' + (y+9) + ' ' + x + ' ' + (y+23)
          + 'V' + (to-23) + 'C' + x + ' ' + (to-9) + ' 43 ' + (to-14) + ' 43 ' + to, colors[lane], 1.8)
      }
      commits.forEach(([lane, age, id, branch, title], i) => {
        const y = 445 + i * 23, color = colors[lane]
        this.label(age, 33, y+4, c.dim, 12, 'right')
        if (!i) {
          this.fill(37, y-6, 12, 12, color, 6)
          this.fill(39, y-4, 8, 8, c.active, 4)
        }
        this.fill(40 + lane*11, y-3, 6, 6, color, 3)
        this.fill(87, y-9, 18, 18, colors[lane+1] + '55', 9)
        this.label(['GS','A','DK','S'][lane], 96, y+4, c.fg, 10, 'center')
        this.label(id, 110, y+4, color, 12)
        let x = 171
        if (branch) {
          const width = Math.ceil(this.ctx.measureText(branch).width) + 8
          this.fill(x, y-8, width, 16, color + '23', 4)
          this.label(branch, x+4, y+4, color, 12)
          x += width + 4
        }
        this.label(title, x, y+4, c.fg, 12, 'left', 309-x)
      })
    })
  }

  document(screen) {
    const {ctx: g, c} = this
    const find = screen === 'Search & replace'
    const review = screen === 'Git review'
    const top = review ? 70 : 42
    const height = (find ? 678 : 772) - top
    const left = 380
    const marks = review ? [[10, 1, c.red], [12, 2, c.gitNew], [20, 1, c.gitNew]] : [[8, 1, c.gitNew], [12, 2, c.gitChanged], [26, 3, c.gitNew], [72, 2, c.gitChanged],
      [123, 6, c.gitNew], [162, 2, c.red], [201, 4, c.gitNew], [241, 2, c.gitChanged]]
    this.clip(324, top, 772, height, () => {
      if (review) return this.diff()
      for (let i = 0; i < 30; i++) {
        const y = 48 + i*25, current = find ? i === 8 : i === 11
        if (current && !find) this.fill(324, y, 772, 25, c.lineBG)
        const number = String(i+1)
        this.code(number, left-18-number.length*10, y+18, current ? c.fg : c.muted)
        for (let j = 0; j < (lines[i][0]?.index || 0); j += 4) {
          this.fill(left+j*10, y, 1, 25, c.muted + '48')
        }
        for (const {word, index, slot} of lines[i]) {
          const x = left + index*10
          let color = c[slot]
          if (find && word === 'ink') {
            const active = current && index === 8
            this.fill(x, y, 30, 25, active ? c.blue : c.match)
            this.fill(x, y+23, 30, 2, c.searchHit)
            color = active ? c.bg : c.fg
          } else if (!find && current && word === 'shift' && index < 30) {
            this.fill(x, y, 50, 25, c.selection)
            this.fill(x+50, y+1, 2, 23, c.fg)
          }
          this.code(word, x, y+18, color)
        }
      }
      for (const [line, count, color] of marks) this.fill(left-10, 48+(line-1)*25, 4, count*25, color)
    })
    const shadow = g.createLinearGradient(1085, 0, 1096, 0)
    shadow.addColorStop(0, '#0000')
    shadow.addColorStop(1, '#0005')
    this.fill(1085, top, 11, height, shadow)
    const thumb = Math.round(height * height / (lines.length * 25))
    this.fill(1096, top, 104, thumb, c.border + 'e0')
    this.clip(1096, top, 104, height, () => {
      g.translate(0, top)
      g.scale(1, height/730)
      g.translate(0, -42)
      for (const [slot, path] of Object.entries(minimap)) {
        g.fillStyle = c[slot]
        g.fill(path)
      }
    })
    this.fill(1096, top+thumb, 104, height-thumb, c.bg + '66')
    for (const [line, count, color] of marks) this.fill(1096, top+(line-1)*height/lines.length, 4, count*height/lines.length, color)
    if (find) findBar(this)
  }

  diff() {
    const c = this.c
    let y = 76
    const row = (n, tokens, sign) => {
      const color = sign === '+' ? c.gitNew : c.red
      if (sign) {
        this.fill(324, y, 772, 25, color+'1b')
        this.fill(324, y, 3, 25, color)
        const start = tokens[0].index
        const end = tokens.at(-1).index + tokens.at(-1).word.length
        this.fill(428+start*10, y, (end-start)*10, 25, color+'31')
        this.code(sign, 407, y+18, color)
      }
      const num = String(n).padStart(3)
      if (sign !== '+') this.code(num, 332, y+18, sign ? color : c.muted)
      if (sign !== '-') this.code(num, 372, y+18, sign ? color : c.muted)
      for (let j = 0; j < (tokens[0]?.index || 0); j += 4) {
        this.fill(428+j*10, y, 1, 25, c.muted + '48')
      }
      for (const {word, index, slot} of tokens) {
        if (slot === 'muted' && word.length > 65) {
          const wrap = word.lastIndexOf(' ', 65)
          this.code(word.slice(0, wrap), 428, y+18, c.muted)
          y += 25
          this.code(word.slice(wrap+1), 468, y+18, c.muted)
          continue
        }
        this.code(word, 428+index*10, y+18, sign ? c.fg : c[slot])
      }
      y += 25
    }
    for (let n = 1; y < 772; n++) {
      if (before.has(n)) row(n, before.get(n), '-')
      row(n, lines[n-1], before.has(n) ? '+' : '')
    }
  }

  status(screen) {
    const find = screen === 'Search & replace', review = screen === 'Git review'
    const c = this.c
    this.fill(0, 772, 1200, 28, c.top)
    this.fill(0, 772, 1200, 1, c.border)
    this.path('M16 791v-8m0 7c0-6 7-2 7-7M14 781a2 2 0 1 1 4 0a2 2 0 1 1-4 0M21 781a2 2 0 1 1 4 0a2 2 0 1 1-4 0M14 793a2 2 0 1 1 4 0a2 2 0 1 1-4 0', c.dim, 1)
    if (review) this.fill(99, 797, 32, 2, c.blue)
    else this.fill(12, 797, 55, 2, c.blue)
    this.path('M77 784l4 4 4-4M1020 783h13m-13 4h11q6 0 2 5h-7l3-3m-3 3 3 3', c.dim, 1)
    for (const [x, text, color] of [
      [34,'main'], [101,'±',c.dim], [116,review ? '13' : '3'], [154,'GO',c.teal], [179,'surfaces.go'],
      [269,'Modified', c.gitChanged], [338,review ? '+4' : '8.8 KiB   ·   318 lines', review ? c.gitNew : c.dim],
      [360,review ? '-4' : '',c.red],
      [690,review ? '' : find ? '3 selected' : '5 selected',c.blue], [770,review ? 'Ln 10, Col 1' : find ? 'Ln 9, Col 12' : 'Ln 12, Col 29'],
      [870,'Tabs 4'], [925,'UTF-8'], [968,'LF',c.dim], [1104,'Go',c.dim],
    ]) this.label(text, x, 790, color, 12)
    for (const x of [140,1088]) this.fill(x, 780, 1, 12, c.border)
    this.path('M1146 786c-4 8 7 11 7 0a7.5 7.5 0 1 0-7 7M1169 780.5h16v11h-16zM1173 789h8', c.dim, 1.4)
    for (const x of [1171,1174,1177,1180,1183]) for (const y of [783,786]) this.fill(x, y, 1.5, 1.5, c.dim)
    for (const x of [1142,1145,1148]) this.fill(x, 782, 2, 2, c.dim, 1)
  }

  draw(screen) {
    const c = this.c
    this.fill(0, 0, 1200, 800, c.bg)
    this.chrome()
    if (screen === 'Appearance') return appearance(this)
    this.tab(680, 148, 'tabs.go', false)
    this.tab(508, 180, 'themes.go', false, 'GO', true)
    this.tab(324, 192, 'surfaces.go', true, 'GO', true)
    this.path('M840 21h10m-5-5v10', c.dim)
    this.fill(0, 42, 324, 730, c.pane)
    if (screen === 'Search & replace') results(this)
    else if (screen === 'Git review') changes(this)
    else {
      this.search(66, 19)
      this.label('Search project', 85, 26, c.muted)
      this.tree()
      this.graph()
    }
    this.fill(323, 0, 1, 772, c.border)
    this.document(screen)
    this.status(screen)
  }
}

// Cards share a supersampling buffer. Each open pane instead retains its
// full canvas for zoom and a downsampled copy for fine text and Git lines.
const buffer = document.createElement('canvas')
export function paint(target, theme, screen, full, scale = 1) {
  const width = Math.min(3840, Math.round(target.getBoundingClientRect().width * devicePixelRatio))
  if (!width) return
  const pixels = Math.min(3840, Math.max(1200, Math.round(width * scale)))
  const canvas = full ?? (width < pixels ? buffer : target)
  if (canvas.width !== pixels) {
    canvas.width = pixels
    canvas.height = Math.round(pixels * 2/3)
  }
  const ctx = canvas.getContext('2d', {alpha: false})
  ctx.setTransform(canvas.width/1200, 0, 0, canvas.height/800, 0, 0)
  new Painter(ctx, theme).draw(screen)
  if (canvas !== target) {
    if (target.width !== width) {
      target.width = width
      target.height = Math.round(width * 2/3)
    }
    const out = target.getContext('2d', {alpha: false})
    out.imageSmoothingQuality = 'high'
    out.drawImage(canvas, 0, 0, target.width, target.height)
  }
}
