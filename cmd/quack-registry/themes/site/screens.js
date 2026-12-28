// Alternate states of the same editor. All measurements use the logical
// coordinate system from editor.js, including when zoomed or side by side.
function field(p, x, y, w, text, count = '', active = true) {
  const c = p.c
  p.fill(x-2, y-2, w+4, 42, c.border, 8)
  p.fill(x, y, w, 38, active ? c.blue : c.border, 6)
  p.fill(x+1, y+1, w-2, 36, c.top, 5)
  p.search(x+15, y+17)
  const len = p.label(text, x+34, y+24, c.fg)
  if (active) p.fill(x+35+len, y+8, 1, 22, c.blue)
  p.label(count, x+w-12, y+23, c.dim, 12, 'right')
}

function button(p, x, y, w, text, active = false) {
  const c = p.c
  p.fill(x, y+2, w, 38, '#0003', 6)
  p.fill(x, y, w, 38, active ? c.blue : c.top, 6)
  p.fill(x+1, y+1, w-2, 36, p.gradient(y, 36, c.fg+'36', c.fg+'13'), 5)
  p.label(text, x+w/2, y+24, active ? c.bg : c.fg, 14, 'center', w-12)
}

export function findBar(p) {
  const c = p.c
  p.fill(324, 678, 876, 94, c.top)
  p.fill(324, 678, 876, 1, c.border)
  p.path('M342 702l4 4 4-4M836 706l4-4 4 4M871 702l4 4 4-4', c.dim)
  field(p, 368, 685, 449, 'ink', '1 of 30')
  p.label('Aa Match case', 910, 708, c.blue, 12)
  p.fill(903, 716, 106, 2, c.blue)
  p.label('ab Whole word', 1023, 708, c.dim, 12)
  p.path('M1128 695v17M1141 698l9 9m-11 0 11-11m23 2 9 9m0-9-9 9', c.dim)
  field(p, 368, 728, 522, 'color', '', false)
  button(p, 903, 728, 106, 'Replace', true)
  button(p, 1016, 728, 106, 'Replace all')
}

const matches = [
  ['controls.go', '52', 'box{b.x + (b.w-n)/2, b.y + 2}, 4, fg)'],
  ['extension_details.go', '196', 'tile, 12, a.bg.mix(a.fg, 24))'],
  ['extension_discovery.go', '256', 'card, 12, a.bg.mix(a.fg, 12))'],
  ['git_avatar_view.go', '97', 'box{x, mid - size/2, size, size}, 4, bg)'],
  ['git_endings.go', '41', 'b, 4, a.gold.opacity(32))'],
  ['git_history_scroll.go', '174', 'window, 3, face)'],
  ['git_history_view.go', '121', 'box{x, mid - height/2, width, height})'],
  ['git_revision_view.go', '296', 'box{x - 7, y + a.lh/2 - 8, 15, 16})'],
  ['icons.go', '271', 'bounds, 2, tint)'],
  ['keycaps.go', '64', 'box{0, 0, w, h}, r, color)'],
  ['surfaces.go', '97', 'shape, radius, fill)'],
]

export function results(p) {
  const c = p.c
  const top = 76
  p.search(66, 19)
  p.label('rounded', 85, 26)
  p.label('×', 300, 26, c.dim)
  p.label('48 matches', 12, top-15, c.dim, 12)
  p.label('↑    ↓    Aa    ab    .*', 177, top-15, c.blue, 13)
  p.fill(229, top-7, 32, 1, c.blue)
  p.clip(0, top, 312, 697-top, () => {
    matches.forEach(([file, n, snippet], i) => {
      const y = top + i*54
      p.fill(0, y, 312, 27, c.fg+'0c')
      p.label('GO', 12, y+17, c.teal, 12)
      p.label(file, 36, y+17, c.fg, 12)
      p.label('1', 294, y+17, c.dim, 12)
      if (!i) p.fill(0, y+27, 312, 27, c.active)
      p.label(n, 32, y+44, c.muted, 12, 'right')
      p.label('p.', 46, y+44, c.dim, 12)
      p.label('rounded', 58, y+44, c.searchHit, 12)
      p.label('(' + snippet, 109, y+44, c.dim, 12, 'left', 191)
    })
  })
  p.scrollbar(314, top, 697-top, 145)
  p.fill(0, 697, 323, 75, c.top)
  p.label('controls.go:52', 12, 718, c.blue, 12)
  p.label('p.rounded(box{b.x + (b.w-n)/2, b.y + (b.h-n)/2,', 12, 738, c.fg, 12, 'left', 298)
  p.label('n, n}, n/2, p.toolHover())', 12, 756, c.fg, 12)
}

export function changes(p) {
  const c = p.c
  p.search(66, 19)
  p.label('Search project', 85, 26, c.muted)
  let y = 42
  for (const [label, files] of [
    ['Unstaged', ['surfaces.go', 'tabs.go', 'themes.go', 'minimap.go', 'paint.go', 'status.go', 'ui.go']],
    ['Staged', ['surfaces_test.go', 'tabs_test.go', 'colors.go', 'colors_test.go', 'go_syntax.go', 'icons.go']],
  ]) {
    const staged = label === 'Staged'
    p.fill(0, y, 323, 23, c.top)
    p.fill(0, y, 323, 1, c.border)
    const w = p.label(label, 34, y+16, c.fg, 12)
    p.label(String(files.length), 46+w, y+16, staged ? c.gitNew : c.gitChanged, 12)
    p.path('M303 ' + (y+9) + 'l4 4 4-4', c.dim)
    p.path(staged ? 'M14 ' + (y+11) + 'l4 4 6-8' : 'M14 59l1-5 7-7 3 3-7 7z', c.dim, 1.2)
    y += 28
    for (const file of files) {
      const added = file.startsWith('colors') || file === 'surfaces_test.go'
      const color = added ? c.gitNew : c.gitChanged
      if (file === 'surfaces.go') {
        p.fill(0, y, 323, 27, c.active)
        p.fill(0, y, 2, 27, c.blue)
      }
      p.label('GO', 12, y+17, c.teal, 12)
      p.label(file, 36, y+18, color)
      p.label(added ? 'A' : 'M', 303, y+17, color, 12, 'center')
      p.path('M271 ' + (y+13) + 'h10' + (staged ? '' : 'm-5-5v10'), c.dim)
      y += 27
    }
    y += 5
  }
  p.fill(0, 702, 323, 70, c.top)
  p.fill(10, 709, 303, 56, c.border, 6)
  p.fill(11, 710, 301, 54, c.bg, 5)
  p.label('Polish the tab strip', 20, 731)
  p.path('M266 756l1-5 7-7 3 3-7 7zM292 750l4 4 6-8', c.blue, 1.4)
  p.fill(324, 42, 876, 28, c.top)
  p.fill(324, 69, 876, 1, c.border)
  p.label('Staging area → Working tree · surfaces.go', 336, 60, c.fg, 12)
  p.label('1 of 3 changes', 604, 60, c.dim, 12)
  p.label('↑     ↓', 966, 61, c.dim, 14)
  p.label('Unified', 1024, 60, c.blue, 12)
  p.fill(1014, 68, 60, 1, c.blue)
  p.label('Split    Gutter', 1083, 60, c.dim, 12)
  p.label('×', 1180, 61, c.dim)
}

function toggle(p, x, y, label, note, on) {
  const c = p.c
  p.fill(x, y, 36, 20, on ? c.blue : c.thumb, 10)
  p.fill(x+(on ? 18 : 2), y+2, 16, 16, on ? c.bg : c.fg, 8)
  p.label(label, x+46, y+15, c.fg, 14)
  if (note) p.label(note, x+46, y+33, c.dim, 12)
}

function slider(p, y, label, amount, value, note) {
  const c = p.c
  p.label(label, 195, y+5, c.fg, 14)
  p.fill(347, y-3, 494, 6, c.thumb, 3)
  p.fill(348, y-2, 492, 4, c.top, 2)
  p.fill(347, y-2, 494*amount, 4, c.blue, 2)
  p.fill(339+494*amount, y-8, 16, 16, c.blue, 8)
  button(p, 869, y-19, 136, '−      ' + value + '      +')
  p.label(note, 195, y+37, c.dim, 12)
}

// Reuse the header's puzzle piece at the editor's tab size.
const extensionsIcon = new Path2D()
extensionsIcon.addPath(new Path2D(document.getElementById('extensions-icon').getAttribute('d')),
  new DOMMatrix().translate(24, 23).rotate(-45).scale(1.82))

export function appearance(p) {
  const c = p.c
  p.fill(0, 42, 1200, 758, c.pane)
  p.label('←  Back to editor', 65, 26, c.dim, 14)
  p.fill(1040, 40, 40, 2, c.blue)
  const tabs = ['Appearance','Editor','Shortcuts','Scrolling','Project tools','Extensions']
  const bounds = [205,350,442,562,675,821,954]
  for (let i = tabs.length-1; i >= 0; i--) {
    p.tab(bounds[i], bounds[i+1]-bounds[i]+10, tabs[i], i===0, ['◉','≡','⌨','↕','⚙',extensionsIcon][i])
  }
  p.scrollbar(1190, 42, 758, 647)
  p.label('Preview', 195, 82, c.fg, 14)
  p.fill(195, 95, 810, 132, c.border, 8)
  p.fill(196, 96, 808, 130, c.bg, 7)
  p.fill(207, 136, 786, 25, c.lineBG)
  p.fill(243, 136, 1, 50, c.border)
  const example = [
    [['const ', 'purple'], ['greet '], ['= ', 'teal'], ['name '], ['=> ', 'teal'], ['{', 'dim']],
    [['    const ', 'purple'], ['message '], ['= ', 'teal'], ['"Hello "', 'green']],
    [['    if ', 'purple'], ['(name '], ['!= ', 'teal'], ['null', 'gold'], [') '], ['print', 'function'], ['(message, name)']],
    [['}', 'dim']],
  ]
  example.forEach((parts,i) => {
    p.code(String(i+1), 215, 129+i*25, i===1 ? c.fg : c.muted)
    let x = 243
    for (const [part, slot = 'fg'] of parts) {
      p.code(part, x, 129+i*25, c[slot])
      x += part.length*10
    }
  })
  for (const [x,w,label,value] of [
    [195,426,'Interface font','DejaVu Sans'], [633,180,'Interface size','−        16 px        +'], [825,180,'Scale','−        Auto        +'],
    [195,426,'Code font','Fira Code'], [633,180,'Code size','−        16 px        +'], [825,180,'Line height','−       150%       +'],
  ]) {
    const y = ['Interface font','Interface size','Scale'].includes(label) ? 260 : 336
    p.label(label, x, y, c.fg, 14)
    button(p, x, y+13, w, value)
  }
  p.label('Built-in themes', 195, 421, c.fg, 14)
  p.builtins.forEach((t,i) => {
    const x = 195+i*205, colors = t.colors
    p.fill(x, 434, 194, 104, t.id === p.theme.id ? c.blue : c.border, 8)
    p.fill(x+2, 436, 190, 100, colors.pane, 6)
    p.fill(x+2, 436, 190, 65, colors.bg, 6)
    p.label(t.name, x+12, 523, colors.fg, 14)
    for (const [offset,y,w,key] of [[13,446,36,'purple'],[53,446,66,'blue'],[31,456,54,'teal'],[89,456,30,'gold'],
      [49,466,28,'green'],[81,466,46,'muted'],[49,476,61,'blue'],[13,486,42,'purple']]) {
      p.fill(x+offset, y, w, 4, colors[key], 2)
    }
  })
  p.label('Installed themes', 195, 585, c.fg, 14)
  p.label(p.theme.pack.name, 195, 605, c.dim, 12, 'left', 305)
  button(p, 530, 560, 475, p.theme.name + '    ▾')
  toggle(p, 195, 644, 'Color status bar by project', 'Uses the project name unless you pick a color.', false)
  toggle(p, 600, 644, 'Highlight current line', 'Show a tint behind the cursor line.', true)
  slider(p, 751, 'Slant angle', .333, '15°', 'Set both sliders to 0 for square tabs.')
}
