const guide = document.querySelector('.guide')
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
