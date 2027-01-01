import { startPond } from '/pond.js?v=directory2'

const motion = matchMedia('(prefers-reduced-motion: reduce)')
const pond = startPond(document.querySelector('canvas'), document.querySelector('.wordmark img'),
  document.querySelector('footer'))

function sync() {
  pond.pause(motion.matches || !!document.querySelector('dialog[open]'))
}

motion.addEventListener('change', sync)
new MutationObserver(pond.repaint).observe(document.documentElement, { attributeFilter: ['data-theme'] })
const dialogs = new MutationObserver(sync)
for (const dialog of document.querySelectorAll('dialog')) dialogs.observe(dialog, { attributeFilter: ['open'] })
sync()
