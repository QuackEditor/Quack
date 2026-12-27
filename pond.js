// Canvas adaptation of Quack's cmd/quack/pond.go and pond_motion.go (MIT).
const { PI, sin, cos, exp, hypot, min, max, abs, random } = Math
const tau = PI * 2
const clamp = (x, lo, hi) => min(hi, max(lo, x))
const sign = x => x < 0 ? -1 : 1
const offset = () => ({ x: 0, y: 0, vx: 0, vy: 0 })
const pads = [
  [7, 74, 77, 2.7, 0], [154, 12, 72, -.7, 1], [282, -26, 90, .15, 0],
  [228, 15, 58, 1.26, 2], [54, 25, 89, .65, 3], [334, 16, 32, -.54, 1],
  [387, 8, 24, 1.1, 2], [432, 20, 8, 2, 3], [22, 164, 10, -.3, 2],
]
const dots = [[65, 139], [83, 130], [55, 150], [312, 73], [327, 71], [419, 9], [446, 30]]
const bank = () => ({ pads: pads.map(offset), dots: dots.map(offset), flower: offset() })
export const dragon = (x, y, heading) => ({ x, y, heading, speed: 30, turn: 0, remaining: 0 })

function disk(ctx, x, y, radius, fill) {
  ctx.fillStyle = fill
  ctx.beginPath()
  ctx.arc(x, y, radius, 0, tau)
  ctx.fill()
}

// Leave room for the wings on a normal glide, even on a short, scrolled page.
export function lane(f, x, y, width, height, size) {
  const s = min(size, width / 145, height / 145)
  const inset = 36 * s
  f.lane = { x: x + inset, y: y + inset, w: width - 2 * inset, h: height - 2 * inset, s }
}

function glide(f, dt, pointer) {
  const lane = f.lane, s = lane.s
  const ux = cos(f.heading), uy = sin(f.heading)
  f.remaining -= dt
  if (f.remaining <= 0) {
    f.remaining = 1.3 + 2.4 * random()
    f.pace = 16 + 28 * random()
    f.bank = sign(f.turn) * (.15 + .95 * random()) * (random() < .8 ? -1 : 1)
  }
  let turn = f.bank, speed = f.pace
  // Bank ahead of the edge. After a long chase, ease down to cruising speed on approach.
  const width = lane.w / s, height = lane.h / s
  const aheadX = f.x + ux * 29 / width, aheadY = f.y + uy * 29 / height
  const outside = max(0, -f.x * width, (f.x - 1) * width, -f.y * height, (f.y - 1) * height)
  if (outside || aheadX < .08 || aheadX > .92 || aheadY < .08 || aheadY > .92) {
    const tx = clamp((.5 - f.x) * width, -80 - outside, 80 + outside)
    const ty = (.5 - f.y) * height
    const angle = Math.atan2(ux * ty - uy * tx, ux * tx + uy * ty)
    turn = clamp(2.5 * angle, -2.2, 2.2)
    speed = 28 + min(170, 1.5 * outside) * max(0, cos(angle))
  }

  // A close chase takes priority over the lane. Steer through the turn even offscreen.
  if (pointer.inside) {
    const dx = (lane.x - pointer.x) / s + f.x * width
    const dy = (lane.y - pointer.y) / s + f.y * height
    const near = clamp((120 - hypot(dx, dy)) / 95, 0, 1)
    const away = Math.atan2(ux * dy - uy * dx, ux * dx + uy * dy + 12)
    turn += (clamp(4 * away, -4, 4) - turn) * near
    speed += (200 - speed) * near
  }
  const driftGain = 1 - exp(-7 * dt)
  f.turn += (turn - f.turn) * driftGain
  f.speed += (speed - f.speed) * driftGain
  const angle = f.turn * dt
  const distance = f.speed * dt
  f.x += cos(f.heading + angle / 2) * distance / width
  f.y += sin(f.heading + angle / 2) * distance / height
  f.heading += angle
}

export function dragonfly(ctx, f, t, dt, pointer, colors) {
  const { x, y, w, h, s } = f.lane
  if (dt) glide(f, dt, pointer)
  ctx.save()
  ctx.translate(x + f.x * w, y + f.y * h)
  ctx.scale(s, s)
  ctx.rotate(f.heading)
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
  disk(ctx, 0, 0, 3.8, colors.teal)
  disk(ctx, 8, 0, 3.1, colors.teal)
  ctx.restore()
}

// Advance from fixed deadlines, skipping missed frames.
const interval = 1000 / 60
export function frameClock(draw) {
  let next = 0, lastFrame = 0
  return now => {
    if (now == null) {
      next = 0
      return
    }
    if (!next) {
      next = now
      lastFrame = now - interval
    }
    if (now + .5 >= next) {
      const steps = 1 + Math.floor((now + .5 - next) / interval)
      next += steps * interval
      // Use elapsed time on uneven refresh rates and limit jumps after a stall.
      draw(min(1 / 30, (now - lastFrame) / 1000))
      lastFrame = now
    }
  }
}

export function startPond(canvas, logo, directoryFooter = null) {
  const ctx = canvas.getContext('2d')
  const upper = bank(), lower = bank(), corner = [offset(), offset()]
  const west = directoryFooter && bank()
  let menuGap, shore, wide, inView = true
  const flies = Array.from({ length: 11 }, offset)
  const above = dragon(.68, .55, -.25)
  const left = dragon(.46, .62, -.9)
  const right = dragon(.54, .38, 2.4)
  const pointer = { x: 0, y: 0, inside: false, moved: 0 }
  const splashes = []
  let w, h, scale, lowerScale, cx, cy, rx, ry, colors, gap
  let top, bottom, air, depth, side
  let time = 0, dt = 0, driftGain = 0, flightGain = 0
  let frame = 0, visible = true, paused = false
  let lastX = 0, lastY = 0, wakeX = 0, wakeY = 0

  function resize() {
    const rect = canvas.getBoundingClientRect()
    const mark = logo.getBoundingClientRect()
    w = rect.width
    h = rect.height
    const ratio = min(2, devicePixelRatio)
    canvas.width = Math.round(w * ratio)
    canvas.height = Math.round(h * ratio)
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
    cx = mark.left + mark.width / 2 - rect.left
    cy = mark.top + mark.height / 2 - rect.top
    rx = mark.width / 2
    ry = mark.height / 2
    if (!directoryFooter) gap = document.querySelector('.tagline').getBoundingClientRect().top - mark.bottom
    scale = min(w / 860, h / 620, 1.8)
    layoutFlights()
    repaint()
  }

  // The directory canvas is fixed while its header and footer scroll.
  function layoutDirectory() {
    const mark = logo.getBoundingClientRect()
    cy = mark.top + ry
    side = mark.left
    wide = side > 134
    scale = min(1.38, h / 660, w / 940)
    shore = wide ? h : max(h, directoryFooter.getBoundingClientRect().bottom + 238 * scale)
    menuGap = document.querySelector('nav').getBoundingClientRect().left - mark.right
    if (menuGap > 70) lane(above, mark.right, mark.top - 32, menuGap, mark.height + 64, .86)
    const width = wide ? side : .46 * w
    const height = wide ? .72 * h : 145 * scale
    const y = wide ? .1 * h : shore - 212 * scale
    lane(left, 0, y, width, height, scale * .88)
    lane(right, w - width, y, width, height, scale * .88)
    inView = wide || mark.bottom > -80 || shore < h + 238 * scale
  }

  function layoutFlights() {
    if (directoryFooter) return layoutDirectory()
    const rect = canvas.getBoundingClientRect()
    const content = document.querySelector('.features').getBoundingClientRect()
    top = max(0, -rect.top)
    bottom = min(h, innerHeight - rect.top)
    side = max(0, content.left - rect.left)
    air = max(62, cy - ry - top - 8)
    depth = max(62, bottom - (content.bottom - rect.top))
    lowerScale = side > 245 * scale ? scale : min(scale, (h - content.bottom + rect.top) / 123)
    const end = document.querySelector('nav').getBoundingClientRect().left - rect.left
    const start = min(.24 * w, end * .32)
    lane(above, start, top, end - start, air, scale * 1.12)
    const wide = side > 145
    const width = wide ? side : .46 * w
    const y = wide ? top + (bottom - top) * .46 : bottom - depth
    const height = bottom - y - (wide ? 74 * lowerScale : 0)
    lane(left, 0, y, width, height, scale * .92)
    lane(right, w - width, y, width, height, scale * .88)
  }

  function repaint() {
    const style = getComputedStyle(canvas)
    const color = key => style.getPropertyValue('--' + key).trim()
    const mix = (a, b, amount) => {
      const channels = [1, 3, 5].map(i => {
        const channel = c => parseInt(color(c).slice(i, i + 2), 16)
        return Math.round(channel(a) + (channel(b) - channel(a)) * amount / 255)
      })
      return 'rgb(' + channels.join(',') + ')'
    }
    const halo = ctx.createRadialGradient(0, 0, 0, 0, 0, 1)
    halo.addColorStop(0, color('spark'))
    halo.addColorStop(.5, color('spark') + '40')
    halo.addColorStop(1, color('spark') + '00')
    let waterline = color('teal')
    if (!directoryFooter) {
      waterline = ctx.createLinearGradient(0, cy + ry, 0, cy + ry + gap)
      waterline.addColorStop(0, color('teal'))
      waterline.addColorStop(.5, color('teal'))
      waterline.addColorStop(1, color('teal') + '00')
    }
    colors = {
      leaf: [72, 130, 192, 255].map(n => mix('water', 'blue', n)),
      flower: [154, 83, 0].map(n => mix('pink', 'light', n)),
      teal: color('teal'), wings: mix('teal', 'light', style.colorScheme === 'light' ? 100 : 196),
      halo, core: mix('spark', 'light', 92), waterline,
    }
    draw(0)
    wake()
  }

  // Let each pad settle independently after the pointer has passed.
  function drift(d, x, y, radius) {
    const dx = (x - pointer.x) / (58 + radius)
    const dy = (y - pointer.y) / (58 + radius)
    const f = pointer.inside ? max(0, 1 - dx * dx - dy * dy) : 0
    const k = f * f * min(1, radius / 24)
    d.x += (k * (10 * dx + 3 * wakeX) - d.x) * driftGain
    d.y += (k * (10 * dy + 3 * wakeY) - d.y) * driftGain
    return [x + d.x, y + d.y]
  }

  function pad(d, x, y, r, angle, shade) {
    const [px, py] = drift(d, x, y, r)
    ctx.fillStyle = colors.leaf[shade]
    ctx.beginPath()
    ctx.moveTo(px, py)
    ctx.arc(px, py, r, angle + .455, angle + tau - .455)
    ctx.fill()
  }

  function drawBank(b, x, y, s, t, sy = s) {
    const size = abs(s)
    pads.forEach(([px, py, r, a, shade], i) => {
      const phase = i * 2.4
      pad(b.pads[i], x + s * (px + 5 * sin(t * .32 + phase)),
        y + sy * (py + 4 * cos(t * .41 + phase)), size * r,
        a + (s < 0 ? PI : 0) + .085 * sin(t * .29 + phase), shade)
    })
    dots.forEach(([px, py], i) => {
      const r = size * (3 + i % 3)
      const [dx, dy] = drift(b.dots[i], x + s * (px + 4 * sin(.4 * t + i)),
        y + sy * (py + 3 * cos(.48 * t + i)), r)
      disk(ctx, dx, dy, r, colors.leaf[1 + i % 3])
    })

    const [fx, fy] = drift(b.flower, x + s * (167 + 6 * sin(t * .32)),
      y + sy * (77 + 4 * cos(t * .41)), size * 34)
    for (const i of [-2, 2, -1, 1, 0]) {
      const r = size * 34 * (1 - .09 * abs(i))
      ctx.save()
      ctx.translate(fx, fy + size * 32)
      ctx.rotate(-PI / 2 + .1 * sin(t * .48) + i * .56)
      ctx.fillStyle = colors.flower[abs(i)]
      ctx.beginPath()
      ctx.moveTo(0, 0)
      ctx.quadraticCurveTo(r, -r, 2 * r, 0)
      ctx.quadraticCurveTo(r, r, 0, 0)
      ctx.fill()
      ctx.restore()
    }
  }

  // Fit the whole resting orbit in its lane. A chase can carry it past any edge.
  function orbit(center, low, high, s, reach, wave) {
    const inset = min(8 * s, (high - low) / 4)
    const radius = min(reach * s, (high - low) / 2 - inset)
    return clamp(center, low + inset + radius, high - inset - radius) + radius * wave / reach
  }

  function firefly(f, homeX, homeY, left, top, right, bottom, t) {
    const s = max(.65, scale)
    const x = orbit(homeX, left, right, s, 43, 32 * sin(t * .36) + 11 * cos(t * 1.1))
    const y = orbit(homeY, top, bottom, s, 29, 22 * sin(.63 * t) + 7 * sin(1.38 * t))
    const speed = 500
    const pull = min(1.65, speed / max(1, hypot(f.x, f.y)))
    let vx = -pull * f.x, vy = -pull * f.y
    if (pointer.inside) {
      const dx = x + f.x - pointer.x, dy = y + f.y - pointer.y
      const d = hypot(dx, dy)
      // Carry momentum through close passes so crossing the cursor doesn't flip direction.
      const lead = .06 * max(0, 1 - d / 32)
      const nx = dx + lead * f.vx, ny = dy + lead * f.vy
      const flee = clamp((110 - d) / 90, 0, 1) ** 2
      const push = speed / max(8, hypot(nx, ny))
      vx += (nx * push - vx) * flee
      vy += (ny * push - vy) * flee
    }
    f.vx += (vx - f.vx) * flightGain
    f.vy += (vy - f.vy) * flightGain
    f.x += f.vx * dt
    f.y += f.vy * dt
    const glow = .5 + .5 * sin(t * 1.73)
    const radius = (12 + 9 * glow) * s
    ctx.save()
    ctx.translate(x + f.x, y + f.y)
    ctx.scale(radius, radius)
    ctx.globalAlpha = .26 + .49 * glow
    disk(ctx, 0, 0, 1, colors.halo)
    ctx.restore()
    ctx.globalAlpha = .57 + .43 * glow
    disk(ctx, x + f.x, y + f.y, (1.6 + 1.15 * glow) * s, colors.core)
    ctx.globalAlpha = 1
  }

  function ring(x, y, a, b, alpha, ink = colors.teal) {
    ctx.strokeStyle = ink
    ctx.globalAlpha = alpha
    ctx.beginPath()
    ctx.ellipse(x, y, a, b, 0, 0, tau)
    ctx.stroke()
    ctx.globalAlpha = 1
  }

  function drawDirectory(t) {
    const size = wide ? min(scale, (side - 10) / 455) : scale * .85
    drawBank(west, 0, shore, size, t, -size)
    drawBank(lower, w, shore, -.77 * size, t + 4)
    if (wide) drawBank(upper, w, 0, -.68 * size, t + 1, .68 * size)

    const start = cx + rx
    if (menuGap > 70 && cy > -60) {
      dragonfly(ctx, above, t, dt, pointer, colors)
      if (menuGap > 220) firefly(flies[0], start + menuGap * .78, cy - 15,
        start, cy - 48, start + menuGap, cy + 48, t + 3)
    }
    dragonfly(ctx, left, t + 1.1, dt, pointer, colors)
    dragonfly(ctx, right, t + 2.6, dt, pointer, colors)
    for (const dir of [-1, 1]) {
      const first = dir < 0 ? 1 : 5
      if (wide) {
        const x = dir < 0 ? 0 : w - side
        for (let i = 0; i < 4; i++) {
          firefly(flies[first + i], x + side * (.5 + .23 * cos(i * 4 + dir)),
            h * (.21 + i * .19 + .065 * dir), x, 0, x + side, h, t + i * 7 + dir)
        }
      } else {
        const y = shore - 210 * scale
        firefly(flies[first], w * (.5 + dir * .27), shore - 137 * scale, 0, y, w, shore, t + dir * 4)
        firefly(flies[first + 1], w * (.5 + dir * .07), shore - 59 * scale, 0, y, w, shore, t + dir)
      }
    }
  }

  function draw(delta) {
    // Let the insects return home when the mouse stops, even if it rests at an edge.
    if (time - pointer.moved > 1.5) pointer.inside = false
    dt = delta
    driftGain = 1 - exp(-7 * dt)
    flightGain = 1 - exp(-13 * dt)
    if (dt) {
      const dx = pointer.x - lastX, dy = pointer.y - lastY
      const k = 1 / max(600 * dt, hypot(dx, dy))
      wakeX = dx * k
      wakeY = dy * k
      lastX = pointer.x
      lastY = pointer.y
      time += dt
    }
    const t = time * .6
    ctx.clearRect(0, 0, w, h)
    for (let i = 0; i < 3; i++) {
      const u = (t / 9 + i / 3 + .08) % 1
      ring(cx, cy, rx + (18 + 136 * u) * scale, ry + (13 + 74 * u) * scale,
        .42 * min(1, 7 * u) * (1 - u), colors.waterline)
    }
    for (let i = splashes.length - 1; i >= 0; i--) {
      const { x, y, start } = splashes[i]
      const u = (time - start) / 1.2
      if (u > 1) splashes.splice(i, 1)
      else ring(x, y, 4 + 108 * u, 3 + 84 * u, .7 * (1 - u) ** 2)
    }
    if (directoryFooter) return drawDirectory(t)
    drawBank(upper, 0, 0, scale, t)
    drawBank(lower, w, h, -lowerScale, t + 4)
    pad(corner[0], 23 * scale, h - 22 * scale, 62 * scale, -.6 + .1 * sin(.35 * t), 2)
    pad(corner[1], (84 + 4 * cos(.4 * t)) * scale, h + 23 * scale, 65 * scale, 2)
    dragonfly(ctx, above, t, dt, pointer, colors)
    dragonfly(ctx, left, t + 1.1, dt, pointer, colors)
    dragonfly(ctx, right, t + 2.6, dt, pointer, colors)
    firefly(flies[0], .38 * w, top + .66 * air, 0, top, w, top + air, t)
    firefly(flies[1], .85 * w, top + .68 * air, 0, top + min(80, air * .6), w, top + air, t + 7)
    firefly(flies[2], .14 * w, bottom - .64 * depth, 0, bottom - depth, w, bottom, t + 3)
    firefly(flies[3], .35 * w, bottom - .32 * depth, 0, bottom - depth, w, bottom, t + 15)
    firefly(flies[4], .69 * w, bottom - .57 * depth, 0, bottom - depth, w, bottom, t + 11)
    firefly(flies[5], .56 * w, top + .38 * air, 0, top, w, top + air, t + 17)
    firefly(flies[6], .56 * w, bottom - .79 * depth, 0, bottom - depth, w, bottom, t + 8)
    if (side > 74) {
      firefly(flies[7], side * .47, h * .38, 0, top, side, bottom, t + 10)
      firefly(flies[8], w - side * .31, h * .46, w - side, top, w, bottom, t + 5)
      firefly(flies[9], side * .75, h * .61, 0, top, side, bottom, t + 19)
      firefly(flies[10], w - side * .72, h * .74, w - side, top, w, bottom, t + 13)
    }
  }

  function active() {
    return visible && !document.hidden && !paused && (inView || splashes.length)
  }

  const advance = frameClock(draw)
  function tick(now) {
    frame = 0
    if (!active()) {
      advance(null)
      return
    }
    advance(now)
    wake()
  }

  function wake() {
    if (!frame && active()) {
      frame = requestAnimationFrame(tick)
    }
  }

  function track(e) {
    const rect = canvas.getBoundingClientRect()
    pointer.x = e.clientX - rect.left
    pointer.y = e.clientY - rect.top
    if (!pointer.inside) {
      lastX = pointer.x
      lastY = pointer.y
    }
    pointer.inside = true
    pointer.moved = time
  }

  const pond = directoryFooter ? document : canvas.parentElement
  pond.addEventListener('pointermove', track)
  pond.addEventListener('pointerdown', e => {
    track(e)
    if (!paused && e.button === 0 && !e.target.closest('nav, a, button:not(.logo), input, select, dialog')) {
      if (splashes.length >= 12) splashes.shift()
      splashes.push({ x: pointer.x, y: pointer.y, start: time })
      wake()
    }
  })
  pond.addEventListener('pointerleave', () => { pointer.inside = false })
  function updateViewport() {
    const wasInView = inView
    layoutFlights()
    if (paused || (wasInView && !inView)) draw(0)
    wake()
  }
  window.addEventListener('scroll', updateViewport, { passive: true })
  window.addEventListener('resize', updateViewport)
  document.addEventListener('visibilitychange', () => {
    advance(null)
    wake()
  })
  new IntersectionObserver(([entry]) => {
    visible = entry.isIntersecting
    if (visible) wake()
  }).observe(canvas)
  const observer = new ResizeObserver(resize)
  observer.observe(canvas)
  observer.observe(logo)
  if (directoryFooter) new ResizeObserver(updateViewport).observe(document.body)
  resize()

  return {
    repaint,
    pause(value) {
      paused = value
      pointer.inside = false
      if (!paused) wake()
    },
  }
}
