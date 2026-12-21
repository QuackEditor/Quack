import { startPond } from './pond.js'

const $ = selector => document.querySelector(selector)
const logo = $('.logo')
const pond = startPond($('canvas'), logo)
const motion = matchMedia('(prefers-reduced-motion: reduce)')
const animate = $('#animate')
const video = $('video')

function syncPond() {
  pond.pause(!animate.checked || !!$('dialog[open]'))
}

function motionPreference() {
  animate.checked = !motion.matches
  syncPond()
}
motion.addEventListener('change', motionPreference)
motionPreference()
animate.addEventListener('change', syncPond)

for (const theme of document.querySelectorAll('#themes button')) {
  theme.addEventListener('click', () => {
    $('#themes [aria-pressed=true]').setAttribute('aria-pressed', 'false')
    theme.setAttribute('aria-pressed', 'true')
    document.documentElement.dataset.theme = theme.dataset.theme
    $('meta[name=theme-color]').content = getComputedStyle(logo).getPropertyValue('--water').trim()
    pond.repaint()
    $('#themes').hidePopover()
  })
}

logo.addEventListener('click', () => {
  const bounce = animate.checked && !motion.matches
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
$('#watch').addEventListener('click', () => {
  $('#tour').showModal()
  syncPond()
  video.play().catch(() => { /* Keep native controls available if playback requires a second tap. */ })
})
$('#tour').addEventListener('close', () => video.pause())

// The published builds still use QuEdit's package and executable names.
const platform = $('#platform')
const instructions = {
  linux: 'Follow the Linux setup guide to install the libraries, then unpack the download and run ./qe.',
  darwin: 'Unzip the file, drag QuEdit into Applications and open it there. See the instructions below if macOS asks you to verify the app.',
  windows: 'Extract the whole folder and open qe.exe. Keep the other files beside it. The ARM64 build is experimental.',
  bsd: 'Install the packages listed for your system, unpack the archive and run ./qe in the unpacked folder.',
}

function updateBuilds() {
  const os = platform.value
  const ext = os === 'windows' || os === 'darwin' ? 'zip' : 'tar.gz'
  const url = 'https://github.com/quedit/quedit/releases/download/v0.9.0/quedit-' + os
  $('#x64').href = url + '-amd64.' + ext
  $('#x64').textContent = os === 'darwin' ? 'Intel' : 'Intel / AMD'
  $('#arm').hidden = os === 'freebsd'
  $('#arm').href = url + '-arm64.' + ext
  $('#arm').textContent = os === 'darwin' ? 'Apple Silicon' : 'ARM64'
  $('#package').hidden = os === 'windows'
  $('#steps').textContent = instructions[os] || instructions.bsd
  $('#guide').href = 'https://github.com/quedit/quedit#' + (os === 'darwin' ? 'macos' : os)
}

const system = navigator.userAgent.toLowerCase()
platform.value = system.includes('windows') ? 'windows' : system.includes('mac os') ? 'darwin'
  : system.match(/(free|net|open)bsd/)?.[0] || 'linux'
platform.addEventListener('change', updateBuilds)
updateBuilds()

$('#download').addEventListener('click', () => {
  $('#install').showModal()
  syncPond()
})
$('#copy').addEventListener('click', async () => {
  const command = $('.command code')
  try {
    await navigator.clipboard.writeText(command.textContent)
    $('#copy').textContent = 'Copied'
  } catch {
    const range = new Range()
    range.selectNodeContents(command)
    getSelection().removeAllRanges()
    getSelection().addRange(range)
    $('#copy').textContent = 'Selected'
  }
})
