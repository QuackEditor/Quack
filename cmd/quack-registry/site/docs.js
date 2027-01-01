const guide = document.querySelector('.guide')
// Let readers open a cropped screenshot at full resolution on small screens.
for (const image of guide.querySelectorAll('p > img[src^="/docs/images/"]')) {
  const link = document.createElement('a')
  link.href = image.src
  link.className = 'screenshot'
  image.replaceWith(link)
  link.append(image)
}
const jump = document.querySelector('.jump')
if (jump) jump.addEventListener('click', event => {
  if (event.target.closest('a')) jump.open = false
})
const chapters = document.getElementById('chapters')
if (chapters) {
  chapters.addEventListener('toggle', () => {
    if (chapters.matches(':popover-open')) chapters.querySelector('[aria-current]').scrollIntoView({block: 'center'})
  })
  const current = document.querySelector('.chapters [aria-current]')
  const menu = current.parentElement
  if (current.offsetTop + current.offsetHeight > menu.clientHeight) menu.scrollTop = current.offsetTop - menu.clientHeight / 2
}

for (const pre of guide.querySelectorAll('pre')) {
  const box = document.createElement('div')
  box.className = 'example'
  pre.before(box)
  const copy = document.createElement('button')
  copy.type = 'button'
  copy.innerHTML = '<svg aria-hidden="true" viewBox="0 0 24 24"><rect x="9" y="9" width="12" height="12" rx="2.5"/><path d="M5 15h-.5A1.5 1.5 0 0 1 3 13.5v-9A1.5 1.5 0 0 1 4.5 3h9A1.5 1.5 0 0 1 15 4.5V5"/></svg>'
  copy.setAttribute('aria-label', 'Copy code')
  copy.setAttribute('aria-live', 'polite')
  copy.title = 'Copy code'
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(pre.textContent)
      copy.textContent = 'Copied'
    } catch {
      const range = new Range()
      range.selectNodeContents(pre)
      getSelection().removeAllRanges()
      getSelection().addRange(range)
      copy.textContent = 'Selected'
    }
    copy.setAttribute('aria-label', copy.textContent)
  }
  box.append(pre, copy)
}

const outline = new Map(Array.from(document.querySelectorAll('.outline a[href^="#"]'), a => [decodeURIComponent(a.hash.slice(1)), a]))
const headings = [...guide.querySelectorAll('h2[id], h3[id]')]
for (const h of headings) {
  const a = document.createElement('a')
  a.href = '#' + h.id
  a.className = 'anchor'
  a.setAttribute('aria-label', 'Link to ' + h.textContent)
  a.textContent = '#'
  h.append(a)
}
if (outline.size) {
  let active
  function updateOutline() {
    const current = headings.findLast(h => h.getBoundingClientRect().top <= 90) || headings[0]
    const link = outline.get(current?.id)
    if (link === active) return
    active?.removeAttribute('aria-current')
    active = link
    if (!active) return
    active.setAttribute('aria-current', 'location')
    const panel = active.parentElement
    const y = active.offsetTop - panel.scrollTop
    if (y < 0 || y + active.offsetHeight > panel.clientHeight) panel.scrollTop = active.offsetTop - panel.clientHeight / 2
  }
  addEventListener('scroll', updateOutline, {passive: true})
  addEventListener('load', updateOutline)
  updateOutline()
}

const findDocs = document.getElementById('find-docs')
const searchDialog = document.getElementById('doc-search')
const query = searchDialog.querySelector('input')
const results = document.getElementById('doc-results')
const message = searchDialog.querySelector('[role=status]')
let index, selected, loading

// Prefer definitions over examples, even for an unqualified name like "edit".
function matches(term) {
  const words = term.split(/[.\s]+/).filter(Boolean)
  const hits = []
  for (const entry of index) {
    const {Title, Alias = '', Page = '', Text} = entry
    const name = Title.toLowerCase()
    const member = name.slice(name.lastIndexOf('.') + 1)
    const alias = Alias.toLowerCase()
    let rank, snippet = '', match = term
    if (!term) {
      if (Page) continue
      rank = 0
    } else if (name === term || alias === term) rank = 0
    else if (member === term) rank = 1
    else if (member.startsWith(term) || member.endsWith(term) || alias.startsWith(term)) rank = 2
    else if (member.includes(term) || alias.includes(term)) rank = 3
    else if (name.startsWith(term)) rank = 4
    else if (name.includes(term)) rank = 5
    else if (words.length && words.every(w => name.includes(w))) rank = 6
    else {
      const heading = name + ' ' + Page.toLowerCase()
      const body = Text.toLowerCase()
      if (!words.length || !words.every(w => heading.includes(w) || body.includes(w))) continue
      const word = words.find(w => !heading.includes(w))
      if (!word) rank = 7
      else {
        rank = words.includes(name) ? 8 : 9
        match = body.includes(term) ? term : word
        const at = body.indexOf(match)
        const offset = at < 25 ? 0 : Math.max(at - 25, body.lastIndexOf(' ', at - 14) + 1)
        snippet = (offset ? '…' : '') + Text.slice(offset, offset + 140)
      }
    }
    hits.push({entry, rank, snippet, match})
  }
  return hits.sort((a, b) => a.rank - b.rank)
}

function highlight(node, text, term) {
  const at = text.toLowerCase().indexOf(term)
  if (!term || at < 0) {
    node.textContent = text
    return
  }
  const mark = document.createElement('mark')
  mark.textContent = text.slice(at, at + term.length)
  node.append(text.slice(0, at), mark, text.slice(at + term.length))
}

function choose(result, reveal = true) {
  if (selected === result) return
  selected?.setAttribute('aria-selected', 'false')
  selected = result
  if (!result) {
    query.removeAttribute('aria-activedescendant')
    return
  }
  result.setAttribute('aria-selected', 'true')
  query.setAttribute('aria-activedescendant', result.id)
  if (reveal) result.scrollIntoView({block: 'nearest'})
}

function searchDocs() {
  if (!index) return
  const term = query.value.trim().toLowerCase().replace(/\(\)$/, '')
  const hits = matches(term)
  const rows = hits.map(({entry, snippet, match}, i) => {
    const row = document.createElement('a')
    row.href = entry.URL
    row.id = 'doc-hit-' + i
    row.tabIndex = -1
    row.setAttribute('role', 'option')
    row.setAttribute('aria-selected', 'false')
    const api = entry.URL.startsWith('/extensions/docs/api/')
    const title = document.createElement(api && entry.Page ? 'code' : 'strong')
    highlight(title, entry.Title, term)
    const context = document.createElement('small')
    highlight(context, entry.Page || entry.Alias || (api ? 'API reference' : 'Guide'), term)
    row.append(title, context)
    if (snippet) {
      const preview = document.createElement('span')
      highlight(preview, snippet, match)
      row.append(preview)
    }
    return row
  })
  results.replaceChildren(...rows)
  results.scrollTop = 0
  choose(rows[0])
  message.textContent = !rows.length ? 'No matches. Try a method, type or guide name.'
    : !query.value.trim() ? 'Guides and API reference'
    : rows.length === 1 ? '1 result' : rows.length + ' results'
}

async function openSearch() {
  if (searchDialog.open) {
    query.select()
    return
  }
  query.value = ''
  searchDialog.showModal()
  if (loading) return
  if (!index) {
    loading = true
    message.textContent = 'Loading docs…'
    try {
      const response = await fetch(searchDialog.dataset.index)
      if (!response.ok) throw new Error(response.statusText)
      index = await response.json()
    } catch {
      message.textContent = 'Could not load the index. Reopen search to retry.'
      return
    } finally {
      loading = false
    }
  }
  searchDocs()
}

findDocs.hidden = false
if (/Mac|iPhone|iPad/.test(navigator.platform)) findDocs.querySelector('kbd').textContent = '⌘ K'
findDocs.onclick = openSearch
searchDialog.querySelector('button').onclick = () => searchDialog.close()
document.addEventListener('keydown', event => {
  if (event.key.toLowerCase() !== 'k' || !(event.ctrlKey || event.metaKey) ||
      event.shiftKey || event.altKey || event.isComposing || event.defaultPrevented ||
      document.querySelector('dialog[open]:not(#doc-search)')) return
  event.preventDefault()
  if (!event.repeat) openSearch()
})
query.oninput = searchDocs
query.onkeydown = event => {
  if (event.isComposing || !selected) return
  if (event.key === 'ArrowDown') choose(selected.nextElementSibling || results.firstElementChild)
  else if (event.key === 'ArrowUp') choose(selected.previousElementSibling || results.lastElementChild)
  else if (event.key === 'Enter') selected.click()
  else return
  event.preventDefault()
}
results.onpointermove = event => {
  const row = event.target.closest('a')
  if (row && event.pointerType === 'mouse') choose(row, false)
}
results.onclick = event => {
  if (event.target.closest('a')) searchDialog.close()
}
