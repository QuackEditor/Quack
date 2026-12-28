import { startPond } from '/pond.js'
import { icon } from './icons.js'
import { paint, prepare, screens } from './editor.js'

const $ = selector => document.querySelector(selector)
const grid = $('#grid'), viewer = $('#viewer'), stage = $('#stage'), help = $('#help'), support = $('#support')
const query = $('#query'), collection = $('#collection'), sort = $('#sort'), favorites = $('#favorites')
const compact = matchMedia('(max-width: 980px)')
const motion = matchMedia('(prefers-reduced-motion: reduce)')
const pond = startPond($('#pond'), $('#wordmark'), $('footer'))

function motionChanged() {
  pond.pause(motion.matches || viewer.open || help.open || support.open)
}
motion.addEventListener('change', motionChanged)
support.onclose = help.onclose = motionChanged
$('#support-open').onclick = () => { support.showModal(); motionChanged() }
support.onclick = e => {
  if (e.target !== support) return
  const b = support.getBoundingClientRect()
  if (e.clientX < b.left || e.clientX > b.right || e.clientY < b.top || e.clientY > b.bottom) support.close()
}
$('#how').onclick = () => { help.showModal(); motionChanged() }
$('#help .close').onclick = () => help.close()
motionChanged()

function el(tag, className = '', text = '') {
  const node = document.createElement(tag)
  node.className = className
  node.textContent = text
  return node
}

function control(label, symbol, click, className = 'square') {
  const node = el('button', className)
  node.title = label
  node.setAttribute('aria-label', label)
  node.append(icon(symbol))
  node.onclick = click
  return node
}

function pressed(button, value) {
  button.setAttribute('aria-pressed', value)
}

const siteThemes = ['Quack', 'Monokai', 'Nord', 'Daylight']
function appearance(name) {
  const value = name.toLowerCase()
  document.documentElement.dataset.theme = value
  for (const button of $('#themes').children) pressed(button, button.dataset.theme === value)
  try { localStorage.setItem('quack-theme', value) } catch {}
  pond.repaint()
}
for (const button of $('#themes').children) {
  button.onclick = () => { appearance(button.dataset.theme); $('#themes').hidePopover() }
}
appearance(siteThemes.find(t => t.toLowerCase() === document.documentElement.dataset.theme) || 'Quack')

function light(hex) {
  const [r, g, b] = hex.slice(1).match(/../g).map(pair => {
    const n = parseInt(pair, 16) / 255
    return n <= .04045 ? n / 12.92 : ((n + .055) / 1.055) ** 2.4
  })
  return .2126*r + .7152*g + .0722*b
}

function normalize(text) {
  return text.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
}

const featured = [
  'built/quack', 'gruvbox-light', 'rose-pine', 'night-owl', 'tokyo-night-light',
  'built/monokai', 'dracula', 'built/daylight', 'built/nord', 'solarized-dark',
  'ayu-light', 'tokyo-night', 'gruvbox-dark', 'atom-one-light', 'aurora',
].map(id => id.includes('/') ? id : 'quack.plenty-themes/' + id)
const byName = new Intl.Collator('en', {numeric: true, sensitivity: 'base'})
const alphabetical = (a, b) => byName.compare(a.name, b.name)
const themes = new Map(), cards = new Map(), saved = new Set()
const storageKey = 'quack-favorite-themes'
let results = [], picks = [], view = [], screen = 0, tone = '', onlySaved = false
const zoomScale = 2.4
const zoomCanvases = stage.getElementsByClassName('enlarged')
stage.style.setProperty('--zoom-scale', zoomScale)
let zoom = false, horizontal = false, point = {x: .5, y: .5}
let toastTimer

function notify(text) {
  clearTimeout(toastTimer)
  for (const toast of document.querySelectorAll('.toast')) toast.hidden = true
  const toast = viewer.open ? $('#viewer .toast') : $('body > .toast')
  toast.textContent = text
  toast.hidden = false
  toastTimer = setTimeout(() => { toast.hidden = true }, 2200)
}

async function copy(value, message) {
  try {
    await navigator.clipboard.writeText(value)
    notify(message)
  } catch {
    window.prompt('Copy to clipboard', value)
  }
}

function collectionLink(pack, text) {
  const link = el('a', '', text)
  link.href = '/extensions/' + pack.id + '/'
  link.target = '_blank'
  link.rel = 'noopener'
  link.title = 'View ' + pack.name + ' and install in Quack'
  return link
}

function saveURL(push = false) {
  const params = new URLSearchParams()
  if (query.value) params.set('q', query.value)
  if (tone) params.set('tone', tone)
  if (collection.value) params.set('pack', collection.value)
  if (sort.value) params.set('sort', sort.value)
  if (onlySaved && !view.length) params.set('favorites', '1')
  if (screen) params.set('screen', screen+1)
  if (picks.length && view.length < 2) params.set('pick', picks.join(','))
  if (view.length) params.set(view.length === 1 ? 'theme' : 'compare', view.join(','))
  const url = location.pathname + location.search + (params.size ? '#' + params : '')
  if (push) history.pushState({preview: true}, '', url)
  else history.replaceState(history.state, '', url)
}

function readURL() {
  const params = new URLSearchParams(location.hash.slice(1))
  const ids = key => [...new Set((params.get(key) || '').split(','))].filter(id => themes.has(id)).slice(0, 3)
  query.value = params.get('q') || ''
  tone = ['dark', 'light'].includes(params.get('tone')) ? params.get('tone') : ''
  collection.value = params.get('pack') || ''
  sort.value = params.get('sort') || ''
  if (collection.selectedIndex < 0) collection.value = ''
  if (sort.selectedIndex < 0) sort.value = ''
  onlySaved = params.has('favorites')
  screen = screens[Number(params.get('screen'))-1] ? Number(params.get('screen'))-1 : 0
  view = ids('compare')
  if (view.length < 2) view = ids('theme').slice(0, 1)
  picks = view.length > 1 ? [...view] : ids('pick')
  refresh()
  if (view.length) openView(view, false)
  else if (viewer.open) viewer.close()
}

function updateFavorites() {
  pressed(favorites, onlySaved)
  $('#favorites b').textContent = saved.size
  $('#favorites b').hidden = !saved.size
  for (const button of document.querySelectorAll('.star')) {
    const active = saved.has(button.dataset.id)
    pressed(button, active)
    button.title = active ? 'Remove from favorites' : 'Add to favorites'
  }
}

function star(theme) {
  const button = control('Favorite ' + theme.name, 'star', () => {
    if (saved.has(theme.id)) saved.delete(theme.id)
    else saved.add(theme.id)
    try { localStorage.setItem(storageKey, JSON.stringify([...saved])) }
    catch { notify('Favorites are only available in this tab') }
    if (onlySaved) refresh()
    else updateFavorites()
  }, 'square star')
  button.dataset.id = theme.id
  pressed(button, saved.has(theme.id))
  return button
}

function updatePicks() {
  $('#tray').hidden = picks.length === 0
  $('#compare').disabled = picks.length < 2
  $('#compare').title = picks.length < 2 ? 'Select another theme' : 'Compare selected themes'
  $('#picks').replaceChildren(...picks.map(id => {
    const t = themes.get(id)
    const chip = control('Remove ' + t.name, 'x', () => togglePick(id), 'chip')
    const dot = el('i')
    dot.style.backgroundColor = t.colors.blue
    chip.prepend(dot, el('span', '', t.name))
    return chip
  }))
  for (const button of grid.querySelectorAll('.pick')) {
    const picked = picks.includes(button.dataset.id)
    if (button.getAttribute('aria-pressed') === String(picked)) continue
    pressed(button, picked)
    button.replaceChildren(icon(picked ? 'check' : 'plus'), 'Compare')
  }
}

function togglePick(id) {
  if (picks.includes(id)) picks = picks.filter(other => other !== id)
  else if (picks.length < 3) picks.push(id)
  else return notify('Remove a theme to compare another one.')
  updatePicks()
  saveURL()
  if (viewer.open) updateAction()
}

$('#clear').onclick = () => { picks = []; updatePicks(); saveURL() }
$('#compare').onclick = () => openView([...picks])

const visible = new Set()
const observer = new IntersectionObserver(entries => {
  for (const {target, isIntersecting} of entries) {
    if (isIntersecting && target.isConnected) {
      visible.add(target)
      if (!viewer.open) paint(target, themes.get(target.dataset.id), screens[screen])
    } else if (visible.delete(target)) {
      target.width = target.height = 0
    }
  }
}, {rootMargin: '320px 0px'})

function canvas(t) {
  const node = el('canvas', 'editor')
  node.width = node.height = 0
  node.dataset.id = t.id
  node.style.backgroundColor = t.colors.bg
  return node
}

function card(t) {
  const item = el('article', 'card')
  const preview = el('button', 'preview')
  preview.setAttribute('aria-label', 'Preview ' + t.name)
  const editor = canvas(t)
  preview.append(editor)
  const summary = el('div', 'summary row')
  const identity = el('button', 'identity')
  identity.title = t.name + ' · ' + (t.authors?.join(', ') || t.pack.author)
  identity.onclick = preview.onclick = () => openView([t.id])
  const by = el('span', 'by')
  const dots = el('i', 'dots')
  for (const role of ['blue','teal','green','gold','red','purple']) {
    const dot = el('i')
    dot.style.background = t.colors[role]
    dots.append(dot)
  }
  by.append(dots, el('span', '', t.pack.name))
  identity.append(el('span', '', t.name), by)
  const pick = el('button', 'outline pick')
  pick.dataset.id = t.id
  pick.setAttribute('aria-label', 'Compare ' + t.name)
  pick.onclick = () => togglePick(t.id)
  summary.append(identity, star(t), pick)
  item.append(preview, summary)
  return item
}

function refresh() {
  const terms = normalize(query.value.trim()).split(/\s+/)
  results = [...themes.values()].filter(t => (!tone || t.tone === tone)
    && (!collection.value || t.pack.id === collection.value)
    && (!onlySaved || saved.has(t.id)) && terms.every(term => t.search.includes(term)))
  if (sort.value === 'name') results.sort(alphabetical)
  else if (sort.value === 'contrast') results.sort((a,b) => b.contrast - a.contrast || alphabetical(a,b))
  else results.sort((a,b) => a.rank - b.rank || alphabetical(a,b))
  for (const b of $('#tone').children) pressed(b, b.dataset.tone === tone)
  $('#count').textContent = results.length
  $('h1').textContent = onlySaved ? 'Favorites' : 'Themes'
  observer.disconnect()
  for (const canvas of visible) canvas.width = canvas.height = 0
  visible.clear()
  grid.replaceChildren(...results.map(t => {
    if (!cards.has(t.id)) cards.set(t.id, card(t))
    return cards.get(t.id)
  }))
  for (const canvas of grid.querySelectorAll('canvas')) observer.observe(canvas)
  $('#empty').hidden = !!results.length
  const first = onlySaved && !saved.size
  $('#empty h2').textContent = first ? 'No favorites yet' : 'No matching themes'
  $('#empty p').textContent = first ? 'Star a theme to keep it here on this device.' : 'Try a different search or clear the filters.'
  updateFavorites()
  updatePicks()
  syncScreens()
}

function filter() {
  refresh()
  saveURL()
  const heading = $('.heading').getBoundingClientRect()
  if (heading.bottom < 0) window.scrollBy(0, heading.bottom)
}
function reset(toSaved) {
  onlySaved = toSaved
  query.value = collection.value = tone = sort.value = ''
  window.scrollTo(0, 0)
  filter()
}
$('footer a:last-child').onclick = e => {
  e.preventDefault()
  window.scrollTo(0, 0)
}
$('#reset').onclick = () => reset(false)
favorites.onclick = () => reset(!onlySaved)
query.oninput = collection.onchange = sort.onchange = filter
for (const b of $('#tone').children) b.onclick = () => { tone = b.dataset.tone; filter() }

for (const box of document.querySelectorAll('.screens')) {
  const field = el('label', 'field')
  const select = el('select')
  select.setAttribute('aria-label', 'Preview screen')
  screens.forEach((name, i) => select.add(new Option(name, i)))
  select.onchange = () => changeScreen(select.selectedIndex)
  field.append(select, icon('down'))
  box.append(control('Previous screen', 'left', () => changeScreen(screen-1)), field,
    control('Next screen', 'right', () => changeScreen(screen+1)))
}

function syncScreens() {
  for (const select of document.querySelectorAll('.screens select')) select.selectedIndex = screen
}
function changeScreen(next) {
  screen = (next + screens.length) % screens.length
  syncScreens()
  saveURL()
  redraw()
}

function redraw() {
  if (!viewer.open) {
    for (const node of visible) paint(node, themes.get(node.dataset.id), screens[screen])
    return
  }
  for (const frame of stage.querySelectorAll('.frame')) {
    const [fit, full] = frame.children
    paint(fit, themes.get(fit.dataset.id), screens[screen], full, zoomScale)
  }
}

// Move just the full-size canvas layers. An inherited property on the stage
// would invalidate every theme option on every pointer move.
function pan(position) {
  point = position
  const travel = 100 / zoomScale - 100
  const transform = `translate3d(${point.x * travel}%, ${point.y * travel}%, 0)`
  for (const node of zoomCanvases) node.style.transform = transform
}

function updateHint() {
  $('#hint').textContent = zoom ? 'Move over a preview to pan · Click to zoom out'
    : view.length === 1 ? '← → Change theme · ↑ ↓ Change screen · Esc Close'
    : '↑ ↓ Change screen · Zoom moves all previews together.'
}

function setZoom(value, position = {x: .5, y: .5}) {
  zoom = value
  if (zoom) pan(position)
  stage.classList.toggle('zoomed', zoom)
  pressed($('#zoom'), zoom)
  $('#zoom span').textContent = zoom ? 'Fit' : 'Zoom'
  updateHint()
}

function viewport(t) {
  const box = el('button', 'viewport')
  box.setAttribute('aria-label', 'Zoom ' + t.name)
  const frame = el('span', 'frame')
  const full = canvas(t)
  full.classList.add('enlarged')
  frame.append(canvas(t), full)
  box.append(frame)
  let drag = null, suppressClick = false
  const clamp = n => Math.min(1, Math.max(0, n))
  function position(e) {
    const rect = frame.getBoundingClientRect()
    return {x: clamp((e.clientX-rect.left)/rect.width), y: clamp((e.clientY-rect.top)/rect.height)}
  }
  box.onclick = e => {
    if (!suppressClick || !e.detail) setZoom(!zoom, e.detail ? position(e) : undefined)
  }
  box.onpointerdown = e => {
    suppressClick = false
    if (!zoom) return
    box.setPointerCapture(e.pointerId)
    drag = {pos: position(e), point}
  }
  box.onpointermove = e => {
    if (!zoom) return
    const pos = position(e)
    if (drag) {
      const dx = (drag.pos.x-pos.x)/(zoomScale-1), dy = (drag.pos.y-pos.y)/(zoomScale-1)
      if (!suppressClick && Math.abs(dx)+Math.abs(dy) < .006) return
      suppressClick = true
      if (e.pointerType === 'touch') {
        pan({x: clamp(drag.point.x+dx), y: clamp(drag.point.y+dy)})
        return
      }
    }
    if (e.pointerType !== 'touch') pan(pos)
  }
  // Browsers can drop the synthetic click immediately after a swipe.
  box.onpointerup = e => {
    if (drag && !suppressClick && e.pointerType === 'touch') {
      suppressClick = true
      setZoom(false)
    }
  }
  box.onlostpointercapture = () => { drag = null }
  return box
}

let frame
function queueDraw() {
  if (!frame) frame = requestAnimationFrame(() => { frame = 0; redraw() })
}
window.addEventListener('resize', queueDraw)

function themeChoices(select, selected) {
  const current = themes.get(selected)
  const choices = [...themes.values()].sort(alphabetical)
  if (!current) select.add(new Option('Add a third theme', ''))
  for (const t of choices) {
    if (!current && view.includes(t.id)) continue
    const option = new Option(t.name + (t.id === selected ? '' : ' · ' + t.pack.name), t.id)
    option.disabled = view.includes(t.id) && t.id !== selected
    select.add(option)
  }
  select.value = selected || ''
}

function stepTheme(index, delta) {
  const pool = results.some(t => t.id === view[index]) && results.some(t => !view.includes(t.id))
    ? results : [...themes.values()].sort(alphabetical)
  let next = pool.findIndex(t => t.id === view[index])
  for (let i = 0; i < pool.length; i++) {
    next = (next + delta + pool.length) % pool.length
    if (!view.includes(pool[next].id)) return replaceTheme(index, pool[next].id)
  }
}

function replaceTheme(index, id) {
  const comparing = view.length > 1
  if (id) view[index] = id
  else view.splice(index, 1)
  if (comparing || view.length > 1) {
    picks = [...view]
    updatePicks()
  }
  drawView()
  saveURL()
}

function pane(t, i) {
  const panel = el('section', 'pane')
  const head = el('div', 'row pane-head')
  const field = el('label', 'field')
  const select = el('select')
  select.setAttribute('aria-label', 'Theme ' + (i+1))
  themeChoices(select, t.id)
  select.onchange = () => replaceTheme(i, select.value)
  field.append(select, icon('down'))
  head.append(control('Previous theme', 'left', () => stepTheme(i, -1)), field,
    control('Next theme', 'right', () => stepTheme(i, 1)), star(t))
  if (view.length > 1) head.append(control('Remove ' + t.name, 'x', () => replaceTheme(i, '')))
  const legend = el('div', 'row legend')
  const author = t.authors?.length ? ' · ' + t.authors.join(', ') : ''
  legend.append(t.pack.id === 'built' ? el('strong', '', t.pack.name) : collectionLink(t.pack, t.pack.name + author + ' ↗'),
    el('span', '', 'Text ' + t.contrast.toFixed(1) + ':1'))
  const palette = el('div', 'palette')
  for (const role of ['bg','fg','blue','teal','purple','green','gold','red','selection','match']) {
    const button = el('button')
    const color = t.colors[role]
    button.title = role + ' · ' + color
    button.setAttribute('aria-label', 'Copy ' + button.title)
    button.style.background = color
    button.onclick = () => copy(color, color + ' copied')
    palette.append(button)
  }
  const preview = viewport(t)
  if (view.length === 1 && document.fullscreenEnabled) {
    const full = el('button', 'full', 'Full size')
    full.append(icon('expand'))
    full.onclick = async () => {
      try { await preview.requestFullscreen() }
      catch { setZoom(true) }
    }
    preview.onfullscreenchange = () => { setZoom(false); queueDraw() }
    legend.append(full)
  }
  panel.append(head, preview, legend, palette)
  return panel
}

function updateAction() {
  const action = $('#action')
  action.hidden = view.length === 2
  if (view.length === 3) action.textContent = 'Clear comparison'
  else if (picks.includes(view[0])) action.textContent = picks.length > 1 ? 'Compare selected' : 'Remove from comparison'
  else action.textContent = 'Add to comparison'
  $('#third').hidden = view.length !== 2
}

function drawView() {
  const single = view.length === 1
  $('#title').textContent = single ? 'Theme preview' : 'Compare ' + view.length + ' themes'
  updateHint()
  $('#layout').hidden = !compact.matches || single
  pressed($('#layout'), horizontal)
  stage.classList.toggle('multiple', !single)
  stage.classList.toggle('horizontal', horizontal)
  stage.replaceChildren(...view.map((id, i) => pane(themes.get(id), i)))
  if (zoom) pan(point)
  if (view.length === 2) {
    const select = $('#third select')
    select.replaceChildren()
    themeChoices(select)
  }
  updateAction()
  updateFavorites()
  redraw()
}

function openView(ids, push = true) {
  view = ids
  if (push) saveURL(true)
  zoom = horizontal = false
  stage.classList.remove('zoomed')
  pressed($('#zoom'), false)
  $('#zoom span').textContent = 'Zoom'
  if (!viewer.open) viewer.showModal()
  motionChanged()
  drawView()
  stage.scrollTop = 0
}

function closeView() {
  if (history.state?.preview) history.back()
  else {
    view = []
    viewer.close()
    saveURL()
  }
}
viewer.oncancel = event => { event.preventDefault(); closeView() }
viewer.onclose = () => {
  stage.replaceChildren()
  motionChanged()
  redraw()
}
$('#close').onclick = $('#back').onclick = closeView
$('#share').onclick = () => copy(location.href, 'Link copied')
$('#zoom').onclick = () => setZoom(!zoom)
$('#layout').onclick = () => { horizontal = !horizontal; drawView() }
compact.onchange = () => { if (viewer.open) drawView() }
$('#third select').onchange = e => { if (e.target.value) replaceTheme(2, e.target.value) }
$('#action').onclick = () => {
  if (view.length === 3) {
    picks = []
    updatePicks()
    closeView()
  } else if (picks.includes(view[0]) && picks.length > 1) {
    view = [...picks]
    drawView()
    saveURL()
  } else {
    togglePick(view[0])
    if (picks.length && picks.includes(view[0])) closeView()
  }
}

function keyboard(e) {
  if (document.fullscreenElement || help.open || support.open || e.ctrlKey || e.metaKey || e.altKey || e.target.matches('input, select')) return
  if (viewer.open) {
    if (e.key === 'ArrowUp') changeScreen(screen-1)
    else if (e.key === 'ArrowDown') changeScreen(screen+1)
    else if (view.length === 1 && e.key === 'ArrowLeft') stepTheme(0, -1)
    else if (view.length === 1 && e.key === 'ArrowRight') stepTheme(0, 1)
    else return
  } else if (e.key === '/') {
    query.focus()
    query.select()
  } else if (e.key.toLowerCase() === 't') {
    const i = siteThemes.findIndex(t => t.toLowerCase() === document.documentElement.dataset.theme)
    appearance(siteThemes[(i+1) % siteThemes.length])
  } else return
  e.preventDefault()
}

async function start() {
  const response = await fetch('catalog.json')
  if (!response.ok) throw new Error('Catalog returned HTTP ' + response.status)
  const data = await response.json()
  await prepare(data)
  for (const [id, pack] of Object.entries(data.packs)) {
    pack.id = id
    collection.add(new Option(pack.name, id))
    if (id !== 'built') $('#packs').append(collectionLink(pack, pack.name + ' ↗'))
  }
  for (const theme of data.themes) {
    const pack = data.packs[theme.id.split('/')[0]]
    const bg = light(theme.colors.bg), fg = light(theme.colors.fg)
    const index = featured.indexOf(theme.id)
    themes.set(theme.id, {
      ...theme, pack, tone: bg > fg ? 'light' : 'dark',
      contrast: (Math.max(bg,fg)+.05)/(Math.min(bg,fg)+.05),
      search: normalize([theme.name, pack.name, pack.author, ...(theme.authors || [])].join(' ')),
      rank: index === -1 ? featured.length : index,
    })
  }
  try {
    for (const id of JSON.parse(localStorage.getItem(storageKey) || '[]')) if (themes.has(id)) saved.add(id)
  } catch {}
  $('#loading').hidden = true
  readURL()
  window.addEventListener('popstate', () => {
    if (viewer.open && !history.state?.preview) {
      view = []
      viewer.close()
      saveURL()
    } else readURL()
  })
  document.addEventListener('keydown', keyboard)
}

start().catch(error => {
  console.error(error)
  $('#loading').hidden = false
  $('#loading').textContent = 'Could not load themes. Refresh to try again.'
})
