// A viewport-sized pond for the directory. Adapted from the homepage's pond.js.
// Keep a clear channel through the middle for the results and long READMEs.
(() => {
  const canvas = document.querySelector('canvas')
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const logo = document.querySelector('.wordmark img')
  const footer = document.querySelector('footer')
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const { PI, sin, cos, min, max, hypot } = Math
  const tau = 2 * PI
  const splashes = []
  const pointer = { x: 0, y: 0, until: -1 }
  let w, h, mark, menu, margin, floor, colors, halo
  let frame = 0, time = 0, last = 0, paused = false

  function palette() {
    const style = getComputedStyle(canvas)
    const color = key => style.getPropertyValue('--' + key).trim()
    const mix = (a, b, amount) => {
      const channels = [1, 3, 5].map(i => {
        const channel = c => parseInt(color(c).slice(i, i + 2), 16)
        return Math.round(channel(a) + (channel(b) - channel(a)) * amount)
      })
      return 'rgb(' + channels.join(',') + ')'
    }
    colors = {
      leaf: [.28, .51, .75, 1].map(n => mix('water', 'blue', n)),
      flower: [.61, .32, 0].map(n => mix('pink', 'light', n)),
      teal: color('teal'), wings: mix('teal', 'light', style.colorScheme === 'light' ? .4 : .77),
      core: mix('spark', 'light', .36),
    }
    halo = ctx.createRadialGradient(0, 0, 0, 0, 0, 1)
    halo.addColorStop(0, color('spark'))
    halo.addColorStop(.5, color('spark') + '40')
    halo.addColorStop(1, color('spark') + '00')
    draw()
  }

  function layout() {
    mark = logo.getBoundingClientRect()
    menu = document.querySelector('nav').getBoundingClientRect()
    margin = mark.left
    floor = footer.getBoundingClientRect().bottom
    if (colors) draw()
    wake()
  }

  function resize() {
    w = canvas.clientWidth
    h = canvas.clientHeight
    const ratio = min(2, devicePixelRatio)
    canvas.width = Math.round(w * ratio)
    canvas.height = Math.round(h * ratio)
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
    layout()
    palette()
  }

  function disk(x, y, r, color) {
    ctx.fillStyle = color
    ctx.beginPath()
    ctx.arc(x, y, r, 0, tau)
    ctx.fill()
  }

  function ring(x, y, rx, ry, alpha) {
    ctx.globalAlpha = alpha
    ctx.strokeStyle = colors.teal
    ctx.beginPath()
    ctx.ellipse(x, y, rx, ry, 0, 0, tau)
    ctx.stroke()
    ctx.globalAlpha = 1
  }

  // Pads float away from the pointer. Insects give it a wider berth.
  function drift(x, y, radius, strength) {
    const dx = x - pointer.x, dy = y - pointer.y
    const d = hypot(dx, dy)
    const gain = min(1, max(0, pointer.until - time)) * max(0, 1 - d / radius) ** 2 * strength / max(10, d)
    return [x + dx * gain, y + dy * gain]
  }

  function bloom(x, y, s, t) {
    ctx.save()
    ctx.translate(x, y)
    ctx.scale(s, s)
    for (const i of [-2, 2, -1, 1, 0]) {
      const r = 30 - 2 * Math.abs(i)
      ctx.save()
      ctx.rotate(-PI / 2 + i * .59 + .055 * sin(t))
      ctx.fillStyle = colors.flower[Math.abs(i)]
      ctx.beginPath()
      ctx.moveTo(0, 0)
      ctx.quadraticCurveTo(r, -r, 2 * r, 0)
      ctx.quadraticCurveTo(r, r, 0, 0)
      ctx.fill()
      ctx.restore()
    }
    ctx.restore()
  }

  // Positions run inward from the water's edge. The flowering bank on the
  // left climbs the shore, while the smaller group on the right trails out.
  const west = [
    [-16, 158, 78, -.8, 0], [30, 88, 59, .38, 1], [116, 10, 78, -2, 0],
    [16, 14, 72, -.85, 3], [130, 92, 40, .78, 2], [204, 19, 38, -.4, 1],
    [218, 75, 12, 1, 2], [265, 26, 17, -2, 3], [47, 197, 12, -.5, 2],
  ]
  const east = [
    [44, 18, 87, -.3, 1], [145, -18, 71, -1.6, 0], [16, 105, 50, 1, 2],
    [118, 49, 39, -.54, 3], [203, 38, 21, .5, 2], [175, 71, 8, 2, 1],
  ]

  function bank(pads, x, y, sx, sy, t) {
    const s = Math.abs(sx)
    pads.forEach(([u, v, r, angle, shade], i) => {
      const phase = t + 2.4 * i
      const [px, py] = drift(x + sx * (u + 4 * sin(phase)), y + sy * (v + 3 * cos(phase)), 58 + r * s, 15 * s)
      const a = angle + (sx < 0 ? PI : 0) + .09 * sin(phase)
      ctx.fillStyle = colors.leaf[shade]
      ctx.beginPath()
      ctx.moveTo(px, py)
      ctx.arc(px, py, s * r, a + .455, a + tau - .455)
      ctx.fill()
    })
    for (let i = 0; i < 5; i++) {
      disk(x + sx * (75 + 12 * i + 4 * sin(t + i)), y + sy * (148 + 12 * cos(i * 2 + t)), s * (3 + i % 3), colors.leaf[1 + i % 3])
    }
    const [fx, fy] = drift(x + sx * (77 + 3 * cos(t)), y + sy * (115 + 4 * sin(t)), 90, 12 * s)
    bloom(fx, fy, s, t)
  }

  function dragonfly(x, y, angle, size, t) {
    const [px, py] = drift(x, y, 136, 74)
    ctx.save()
    ctx.translate(px, py)
    ctx.scale(size, size)
    ctx.rotate(angle)
    ctx.fillStyle = colors.teal
    ctx.beginPath()
    ctx.roundRect(-31, -1.3, 32, 2.6, 1.3)
    ctx.fill()
    const flutter = .5 + .5 * sin(tau * 1.25 * t)
    for (const pair of [-1, 1]) {
      const r = 14 - pair - 1.6 * flutter
      for (const side of [-1, 1]) {
        ctx.save()
        ctx.rotate(side * (1.59 + pair * .36 + .14 * flutter))
        ctx.translate(4 + r, 0)
        ctx.beginPath()
        ctx.arc(.69 * r, 0, .32 * r, -PI / 2, PI / 2)
        ctx.arc(-.69 * r, 0, .20 * r, PI / 2, -PI / 2)
        ctx.fillStyle = colors.wings
        ctx.fill()
        ctx.restore()
      }
    }
    disk(0, 0, 3.8, colors.teal)
    disk(8, 0, 3.1, colors.teal)
    ctx.restore()
  }

  function firefly(x, y, t) {
    const [px, py] = drift(x + 13 * sin(.54 * t) + 4 * cos(1.7 * t), y + 14 * cos(.73 * t), 110, 82)
    const glow = .5 + .5 * sin(1.73 * t)
    const s = min(1, w / 700)
    const r = (12 + 9 * glow) * s
    ctx.save()
    ctx.translate(px, py)
    ctx.scale(r, r)
    ctx.globalAlpha = .26 + .49 * glow
    disk(0, 0, 1, halo)
    ctx.restore()
    disk(px, py, (1.5 + glow) * s, colors.core)
  }

  function draw() {
    const t = time * .6
    ctx.clearRect(0, 0, w, h)
    const cx = mark.left + mark.width / 2, cy = mark.top + mark.height / 2
    const scale = min(1.1, w / 930)
    for (let i = 0; i < 3; i++) {
      const u = (t / 9 + i / 3 + .08) % 1
      ring(cx, cy, mark.width / 2 + (12 + 115 * u) * scale, mark.height / 2 + (9 + 54 * u) * scale,
        .42 * min(1, 7 * u) * (1 - u))
    }
    const wide = margin > 134
    const size = min(1.38, h / 660, w / 940)
    const bankSize = wide ? min(size, (margin - 12) / 290) : size * .85
    const shore = wide ? h : max(h, floor + 238 * size)
    bank(west, 0, shore, bankSize, -bankSize, t * .46)
    bank(east, w, shore, -.77 * bankSize, -.77 * bankSize, 3 + t * .42)
    if (wide) bank(east, w, 0, -.68 * bankSize, .68 * bankSize, 1 + t * .4)

    // Fly through the gap between the wordmark and the menu, even when
    // there is no space beside the content on a narrow device.
    const gap = menu.left - mark.right
    if (gap > 70 && cy > -60) {
      const u = .49 * t
      const x = mark.right + gap * (.5 + .27 * sin(u))
      dragonfly(x, cy + 14 * cos(u), Math.atan2(-14 * sin(u), .27 * gap * cos(u)), min(.86, gap / 300), t)
      if (gap > 220) firefly(mark.right + gap * .78, cy - 15, t + 3)
    }

    // Follow elliptical paths, turning along the tangent of each flight.
    for (const side of [-1, 1]) {
      const u = side < 0 ? t * .38 - 2.4 : t * .46 + .65
      const dx = wide ? .22 * margin : .12 * w
      const dy = wide ? .21 * h : 27 * size
      const x = w / 2 + side * (wide ? (w - margin) / 2 : .13 * w)
      const y = wide ? h * .49 : shore - 139 * size
      dragonfly(x + dx * sin(u), y + dy * cos(u), Math.atan2(-dy * sin(u), dx * cos(u)), size * .88, t + side)
      if (wide) {
        for (let i = 0; i < 4; i++) {
          const fx = x + margin * .23 * cos(i * 4 + side)
          firefly(fx, h * (.21 + i * .19 + .065 * side), t + i * 7 + side)
        }
      } else {
        firefly(x + side * .14 * w, shore - 137 * size, t + side * 4)
        firefly(x - side * .06 * w, shore - 59 * size, t + side)
      }
    }
    for (let i = splashes.length - 1; i >= 0; i--) {
      const { x, y, start } = splashes[i]
      const u = (time - start) / 1.2
      if (u > 1) splashes.splice(i, 1)
      else ring(x, y, 4 + 108 * u, 3 + 84 * u, .7 * (1 - u) ** 2)
    }
  }

  function wake() {
    // When reading a long description on a narrow screen, both banks can
    // be off screen. Keep the canvas idle until the next click or scroll.
    if (!frame && !paused && (margin > 134 || mark.bottom > -80 || floor < h || splashes.length)) {
      frame = requestAnimationFrame(tick)
    }
  }

  function tick(now) {
    frame = 0
    if (!last || now - last >= 16) {
      if (last) time += min(.05, (now - last) / 1000)
      last = now
      draw()
    }
    wake()
  }

  function sync() {
    paused = reduced.matches || document.hidden || !!document.querySelector('dialog[open]')
    cancelAnimationFrame(frame)
    last = 0
    frame = 0
    if (paused) {
      pointer.until = -1
      splashes.length = 0
      draw()
    }
    wake()
  }

  window.addEventListener('pointermove', e => {
    if (paused) return
    pointer.x = e.clientX
    pointer.y = e.clientY
    pointer.until = time + 1.5
  }, { passive: true })
  window.addEventListener('pointerdown', e => {
    if (paused || e.button !== 0 || e.target.closest('nav, a, button, input, select, dialog')) return
    if (splashes.length >= 12) splashes.shift()
    splashes.push({ x: e.clientX, y: e.clientY, start: time })
    wake()
  })
  window.addEventListener('scroll', layout, { passive: true })
  document.addEventListener('visibilitychange', sync)
  reduced.addEventListener('change', sync)
  new MutationObserver(palette).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  const dialogs = new MutationObserver(sync)
  for (const dialog of document.querySelectorAll('dialog')) dialogs.observe(dialog, { attributes: true, attributeFilter: ['open'] })
  new ResizeObserver(resize).observe(canvas)
  new ResizeObserver(layout).observe(document.body)
  resize()
  sync()
})()
