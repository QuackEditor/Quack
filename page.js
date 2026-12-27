const $ = selector => document.querySelector(selector)
const logo = $('.logo')
const motion = matchMedia('(prefers-reduced-motion: reduce)')
const video = $('video')
let pond

function syncPond() {
  pond?.pause(motion.matches || !!$('dialog[open]'))
}

motion.addEventListener('change', syncPond)
// Let the page paint first. A direct tour visit can skip the pond entirely.
requestAnimationFrame(async function loadPond() {
  const modal = $('dialog[open]')
  if (modal) {
    modal.addEventListener('close', loadPond, { once: true })
    return
  }
  const { startPond } = await import('./pond.js' + new URL(import.meta.url).search)
  pond = startPond($('canvas'), logo)
  syncPond()
})

const themes = [...document.querySelectorAll('#themes button')]
function setTheme(theme) {
  $('#themes [aria-pressed=true]').setAttribute('aria-pressed', 'false')
  theme.setAttribute('aria-pressed', 'true')
  document.documentElement.dataset.theme = theme.dataset.theme
  $('meta[name=theme-color]').content = getComputedStyle(logo).getPropertyValue('--water').trim()
  pond?.repaint()
}
for (const theme of themes) {
  theme.addEventListener('click', () => {
    setTheme(theme)
    try { localStorage.setItem('quack-theme', theme.dataset.theme) } catch {}
    $('#themes').hidePopover()
  })
}
// The page's head already applied the saved theme. An unknown one falls back to the first.
setTheme(themes.find(theme => theme.dataset.theme === document.documentElement.dataset.theme) || themes[0])

document.addEventListener('keydown', e => {
  if (e.key.toLowerCase() !== 't' || e.repeat || e.isComposing || e.defaultPrevented ||
      e.ctrlKey || e.metaKey || e.altKey || e.target.isContentEditable ||
      e.target.closest('input, textarea, select, dialog')) return
  const active = themes.findIndex(button => button.getAttribute('aria-pressed') === 'true')
  themes[(active + 1) % themes.length].click()
})

logo.addEventListener('click', () => {
  const bounce = !motion.matches
  if (bounce) {
    $('.logo img').animate([
      { transform: 'scale(1.05, .91)' },
      { transform: 'translateY(-13px) rotate(3deg)' },
      { transform: 'rotate(-2deg)' },
      { transform: 'none' },
    ], { duration: 500, easing: 'ease-out' })
  }
  $('.logo span').animate([
    { opacity: 0 },
    { opacity: 1, offset: .18, transform: bounce ? 'translateY(-18px) rotate(-13deg)' : 'none' },
    { opacity: 1, offset: .68, transform: bounce ? 'translateY(-22px) rotate(-10deg)' : 'none' },
    { opacity: 0, transform: bounce ? 'translateY(-32px) rotate(-13deg)' : 'none' },
  ], 900)
})

const tooltip = $('#feature')
let current
function hideInfo() {
  current?.removeAttribute('aria-describedby')
  current = null
  tooltip.hidden = true
}

function showInfo(button) {
  hideInfo()
  current = button
  tooltip.textContent = button.dataset.info
  tooltip.hidden = false
  button.setAttribute('aria-describedby', 'feature')
  const rect = button.getBoundingClientRect()
  const x = rect.left + (rect.width - tooltip.offsetWidth) / 2
  const y = rect.top - tooltip.offsetHeight - 8
  tooltip.style.left = Math.max(10, Math.min(x, innerWidth - tooltip.offsetWidth - 10)) + 'px'
  tooltip.style.top = (y >= 8 ? y : rect.bottom + 8) + 'px'
}

for (const button of document.querySelectorAll('.features button')) {
  button.addEventListener('pointerenter', e => {
    if (e.pointerType === 'mouse') showInfo(button)
  })
  button.addEventListener('pointerleave', e => {
    if (e.pointerType === 'mouse' && button === current) hideInfo()
  })
  button.addEventListener('focus', () => {
    if (button.matches(':focus-visible')) showInfo(button)
  })
  button.addEventListener('blur', () => { if (button === current) hideInfo() })
  button.addEventListener('click', () => showInfo(button))
}
document.addEventListener('pointerdown', e => { if (!current?.contains(e.target)) hideInfo() })
document.addEventListener('keydown', e => { if (e.key === 'Escape') hideInfo() })
window.addEventListener('scroll', hideInfo, { passive: true })
window.addEventListener('resize', hideInfo)

for (const dialog of document.querySelectorAll('dialog')) {
  dialog.addEventListener('click', e => {
    if (e.target !== dialog) return
    const box = dialog.getBoundingClientRect()
    if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom) {
      dialog.close()
    }
  })
  dialog.addEventListener('close', syncPond)
}
const playTour = $('#play-tour')
function startVideo() {
  video.play().catch(error => {
    // Direct links can open without a user gesture.
    if (error.name === 'NotAllowedError' && $('#tour').open) playTour.hidden = false
  })
}
playTour.addEventListener('click', startVideo)
video.addEventListener('play', () => { playTour.hidden = true })

// Pages can serve the old HTML for ten minutes. Check only when someone
// wants to watch, and keep the embedded details if the request stalls.
async function currentTour(signal) {
  try {
    const response = await fetch('/?tour=' + Date.now(), { cache: 'no-store', signal })
    if (response.ok) {
      const template = document.createElement('template')
      template.innerHTML = await response.text()
      const latest = template.content.querySelector('#tour video[data-src][data-poster]')
      if (latest) return latest
    }
  } catch {
    // Offline, timed out or closed.
  }
  return video
}

let tourRequest
async function openTour() {
  $('#tour').showModal()
  syncPond()
  const request = tourRequest = new AbortController()
  const timer = setTimeout(() => request.abort(), 1500)
  const latest = await currentTour(request.signal)
  clearTimeout(timer)
  if (tourRequest !== request) return
  video.poster = latest.dataset.poster
  if (video.getAttribute('src') !== latest.dataset.src) {
    video.src = latest.dataset.src
    video.setAttribute('aria-label', latest.getAttribute('aria-label'))
    $('#tour').setAttribute('aria-label', latest.closest('dialog').getAttribute('aria-label'))
    playTour.setAttribute('aria-label', latest.closest('dialog').querySelector('#play-tour').getAttribute('aria-label'))
  }
  startVideo()
}
$('#watch').addEventListener('click', openTour)
if (location.hash === '#tour') openTour()
$('#tour').addEventListener('close', () => {
  playTour.hidden = true
  tourRequest?.abort()
  tourRequest = null
  video.pause()
  if (location.hash === '#tour') history.replaceState(null, '', location.pathname + location.search)
})

const copyIcon = '<rect x="9" y="9" width="12" height="12" rx="2.5"/><path d="M5 15h-.5A1.5 1.5 0 0 1 3 13.5v-9A1.5 1.5 0 0 1 4.5 3h9A1.5 1.5 0 0 1 15 4.5V5"/>'
const checkIcon = '<path d="m5 12.5 4.5 4.5L19 7.5"/>'

function setCopyLabel(button, label) {
  button.title = button.ariaLabel = label
  button.nextElementSibling.textContent = label === 'Copy' ? '' : label
  // "Selected" stays a word: the visitor still has to copy by hand.
  button.innerHTML = label === 'Selected' ? label
    : `<svg viewBox="0 0 24 24" aria-hidden="true">${label === 'Copied' ? checkIcon : copyIcon}</svg>`
}

const platform = $('#platform')
const downloads = $('#release').href.replace('/tag/', '/download/')
$('#checksums').href = downloads + '/SHA256SUMS'

// Linux packages by the value of their option. Other choices use the archive.
const linuxPackages = {
  deb: {
    command: 'sudo apt install ./',
    steps: 'For Ubuntu 24.04, Debian 13 and newer. It installs everything Quack needs.',
  },
  rpm: {
    command: 'sudo dnf install ./',
    steps: 'For Fedora. It installs everything Quack needs.',
  },
  zypper: {
    command: 'sudo zypper install --allow-unsigned-rpm ./',
    steps: 'For openSUSE Tumbleweed. It installs everything Quack needs.',
  },
}
const linuxPackage = () => platform.value === 'linux' ? linuxPackages[$('#package').value] : undefined

const instructions = {
  linux: 'Follow the Linux setup guide to install the libraries, then unpack the download and run ./quack.',
  darwin: 'Unzip the file, drag Quack into Applications and open it there. See the instructions below if macOS asks you to verify the app.',
  windows: 'Extract the whole folder and open quack.exe. Keep the other files beside it.',
  bsd: 'Install the packages listed for your system, unpack the archive and run ./quack in the unpacked folder.',
}

function updateBuilds() {
  const os = platform.value
  const pack = linuxPackage()
  const ext = pack ? $('#package').value === 'deb' ? 'deb' : 'rpm'
    : os === 'windows' || os === 'darwin' ? 'zip' : 'tar.gz'
  $('#packages').hidden = os !== 'linux'
  const url = downloads + '/quack-' + os
  $('#x64').href = url + '-amd64.' + ext
  $('#x64').textContent = os === 'darwin' ? 'Intel' : 'Intel / AMD'
  const arm = $('#arm')
  arm.href = url + '-arm64.' + ext
  arm.textContent = os === 'darwin' ? 'Apple Silicon' : 'ARM64'
  $('#orz').hidden = os === 'windows'
  $('#scoop').hidden = os !== 'windows'

  // Without a filter, mise can pick another BSD's archive for the same CPU.
  const bsd = os.endsWith('bsd')
  const command = $('#mise-command')
  const install = bsd ? `mise use -g 'github:QuackEditor/Quack[matching=${os}]'`
                      : 'mise use -g github:QuackEditor/Quack'
  if (command.textContent !== install) {
    command.textContent = install
    setCopyLabel($('#copy-mise'), 'Copy')
  }

  $('#steps').textContent = pack?.steps || instructions[os] || instructions.bsd
  $('#guide').hash = os === 'darwin' ? 'macos' : os
}

const system = navigator.userAgent.toLowerCase()
platform.value = system.includes('windows') ? 'windows' : system.includes('mac os') ? 'darwin'
  : system.match(/(free|net|open)bsd/)?.[0] || 'linux'
platform.addEventListener('change', updateBuilds)
$('#package').addEventListener('change', updateBuilds)
updateBuilds()

$('#download').addEventListener('click', () => {
  $('#install').showModal()
  syncPond()
})

$('#support-open').addEventListener('click', () => {
  $('#support').showModal()
  syncPond()
})

const systemNotes = {
  linux: 'Keep the quack-libs folder beside the executable for systems without SDL3.',
  freebsd: 'Use pkg as root, then run Quack as your regular user in an X session.',
  netbsd: 'Include the X11 sets and keep the bundled SDL3 library in quack-libs.',
  openbsd: 'Include the X11 sets and use pkg_add for SDL3 and the other packages.',
}

// Let the browser follow the release link normally while we show the next steps.
for (const link of document.querySelectorAll('.builds a')) {
  link.addEventListener('click', () => {
    const os = platform.value
    const name = platform.selectedOptions[0].textContent
    $('#setup-title').textContent = 'Install on ' + name
    $('#darwin-setup').hidden = os !== 'darwin'
    $('#windows-setup').hidden = os !== 'windows'
    const pack = linuxPackage()
    const file = link.pathname.split('/').pop()
    $('#package-setup').hidden = !pack
    if (pack) $('#package-command').textContent = pack.command + file
    $('#unix-setup').hidden = !!pack || !systemNotes[os]
    if (!pack && systemNotes[os]) {
      $('#requirements').textContent = name + ' dependencies'
      $('#requirements').href = $('#guide').href
      $('#system-note').textContent = systemNotes[os]
      $('#unix-guide').href = $('#guide').href
      $('#unix-guide').hash = 'unix-install'
      $('#unpack').textContent = `tar -xzf ${file}\ncd quack\n./quack`
    }
    $('#install').close()
    $('#setup').showModal()
  })
}

for (const button of document.querySelectorAll('.command button')) {
  let reset
  setCopyLabel(button, 'Copy')
  button.closest('dialog').addEventListener('close', () => setCopyLabel(button, 'Copy'))
  button.addEventListener('click', async () => {
    const command = button.parentElement.querySelector('code')
    let label = 'Copied'
    try {
      await navigator.clipboard.writeText(command.textContent)
    } catch {
      const range = new Range()
      range.selectNodeContents(command)
      getSelection().removeAllRanges()
      getSelection().addRange(range)
      label = 'Selected'
    }
    clearTimeout(reset)
    setCopyLabel(button, label)
    if (label === 'Copied') reset = setTimeout(setCopyLabel, 2000, button, 'Copy')
  })
}
