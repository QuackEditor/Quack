// Shoot the checked-out gh-pages tree at 2x with no personal browser state.
const { chromium } = require('playwright-core')
const { resolve } = require('node:path')
const { existsSync, statSync } = require('node:fs')

async function shoot() {
  const b = await chromium.launch({
    executablePath: '/usr/bin/google-chrome',
    args: ['--disable-dev-shm-usage'],
  })
  try {
    const p = await b.newPage({ viewport: { width: 1536, height: 816 }, deviceScaleFactor: 2 })
    await p.route('**/*', async route => {
      const url = new URL(route.request().url())
      if (url.hostname !== 'quackeditor.com') return route.abort()
      let path = resolve('assets', '.' + url.pathname)
      if (!existsSync(path)) return route.abort()
      if (statSync(path).isDirectory()) path += '/index.html'
      await route.fulfill({ path })
    })
    const pages = {
      home: '/',
      directory: '/extensions/',
      docs: '/extensions/docs/',
      tutorial: '/extensions/docs/getting-started/',
    }
    for (const [shot, url] of Object.entries(pages)) {
      await p.goto('https://quackeditor.com' + url)
      await p.evaluate(() => document.fonts.ready)
      await p.waitForTimeout(1000)
      await p.screenshot({ path: 'shots/' + shot + '.png' })
    }
  } finally {
    await b.close()
  }
}
shoot()
