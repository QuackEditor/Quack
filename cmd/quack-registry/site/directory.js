const themes = [...document.querySelectorAll('#themes button')]
function selectTheme(selected) {
  for (const button of themes) button.setAttribute('aria-pressed', String(button === selected))
  document.documentElement.dataset.theme = selected.dataset.theme
  document.querySelector('meta[name=theme-color]').content = getComputedStyle(document.documentElement).getPropertyValue('--water').trim()
}
selectTheme(themes.find(button => button.dataset.theme === document.documentElement.dataset.theme) || themes[0])
for (const button of themes) {
  button.onclick = () => {
    selectTheme(button)
    try { localStorage.setItem('quack-theme', button.dataset.theme) } catch {}
    document.querySelector('#themes').hidePopover()
  }
}
document.addEventListener('keydown', event => {
  if (event.key.toLowerCase() !== 't' || event.repeat || event.isComposing || event.defaultPrevented ||
      event.ctrlKey || event.metaKey || event.altKey || event.target.isContentEditable ||
      event.target.closest('input, textarea, select, dialog') || document.querySelector('dialog[open]')) return
  const i = themes.findIndex(button => button.getAttribute('aria-pressed') === 'true')
  themes[(i + 1) % themes.length].click()
})

const support = document.querySelector('#support')
document.querySelector('#support-open').onclick = () => support.showModal()
support.addEventListener('click', event => {
  if (event.target !== support) return
  const b = support.getBoundingClientRect()
  if (event.clientX < b.left || event.clientX > b.right || event.clientY < b.top || event.clientY > b.bottom) support.close()
})

for (const toggle of document.querySelectorAll('.resources button')) {
  const panel = document.getElementById(toggle.getAttribute('aria-controls'))
  toggle.onclick = () => {
    panel.hidden = !panel.hidden
    toggle.setAttribute('aria-expanded', String(!panel.hidden))
  }
}

for (const row of document.querySelectorAll('.command')) {
  const [value, button, status] = row.children
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(value.textContent)
      button.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5"/></svg>'
      button.dataset.copied = ''
      status.textContent = button.title = 'Copied'
    } catch {
      const range = new Range()
      range.selectNodeContents(value)
      getSelection().removeAllRanges()
      getSelection().addRange(range)
      delete button.dataset.copied
      status.textContent = button.title = button.textContent = 'Selected'
    }
  }
}

const list = document.querySelector('.cards')
if (list) {
  const [query, category, sort] = document.querySelector('.filters').children
  const status = document.querySelector('[role=status]')
  const cards = [...list.children].map(card => ({
    card,
    text: [card.dataset.id, ...Array.from(card.querySelectorAll('.identity, .description, .category'), el => el.textContent)].join(' ').toLowerCase(),
    categories: [...card.querySelectorAll('.category')].map(el => el.textContent)
  }))
  function filter() {
    const words = query.value.toLowerCase().trim().split(/\s+/)
    let count = 0
    for (const {card, text, categories} of cards) {
      card.hidden = (category.value && !categories.includes(category.value)) || !words.every(word => text.includes(word))
      if (!card.hidden) count++
    }
    status.textContent = count ? count + (count === 1 ? ' result' : ' results') : 'No matching extensions'
  }
  function order() {
    cards.sort(({card: {dataset: a}}, {card: {dataset: b}}) => {
      const by = sort.value === 'Stars' ? b.stars - a.stars : sort.value === 'Author' ? a.author.localeCompare(b.author) : 0
      return by || a.name.localeCompare(b.name) || a.id.localeCompare(b.id)
    })
    list.replaceChildren(...cards.map(item => item.card))
  }
  query.oninput = category.onchange = filter
  sort.onchange = order
  filter()
  order()
}

const viewer = document.querySelector('#screenshot')
if (viewer && viewer.showModal) {
  const viewport = viewer.querySelector('.viewport')
  const photo = viewport.querySelector('img')
  const zoom = viewer.querySelector('.zoom')
  function size(fit) {
    // At actual size each captured pixel occupies one physical display pixel.
    photo.style.width = fit ? '' : photo.naturalWidth / devicePixelRatio + 'px'
    viewport.classList.toggle('fit', fit)
    zoom.textContent = fit ? 'Actual size' : 'Fit to window'
    viewport.scrollTo((viewport.scrollWidth - viewport.clientWidth) / 2, 0)
  }
  for (const link of document.querySelectorAll('.preview')) {
    link.onclick = event => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || !link.firstElementChild.naturalWidth) return
      event.preventDefault()
      photo.alt = link.firstElementChild.alt
      photo.src = link.href
      viewer.showModal()
      size(false)
      viewport.focus()
    }
  }
  photo.onload = () => size(false)
  photo.onclick = zoom.onclick = () => size(!viewport.classList.contains('fit'))
  viewer.querySelector('.close').onclick = () => viewer.close()
  viewport.onclick = event => { if (event.target === viewport) viewer.close() }
  window.addEventListener('resize', () => {
    if (viewer.open) size(viewport.classList.contains('fit'))
  })
}
