import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { captureWebOrigin } from './dev-ports.mjs'

const base = process.env.PREVIEW_BASE_URL ?? captureWebOrigin()
const outDir = path.resolve(fileURLToPath(new URL('../tmp/local-preview', import.meta.url)))
fs.mkdirSync(outDir, { recursive: true })

const pages = [
  { name: '01-homepage', path: '/' },
  { name: '02-gifts', path: '/gifts' },
  { name: '03-how', path: '/how' },
  { name: '04-company-login', path: '/login/company?live=1' },
  { name: '05-recipient-login', path: '/login/recipient' },
]

const browser = await chromium.launch()
const desktop = await browser.newPage({ viewport: { width: 1440, height: 900 } })
const mobile = await browser.newPage({ viewport: { width: 390, height: 844 } })

for (const { name, path: route } of pages) {
  const url = `${base}${route}`
  for (const [tag, page] of [
    ['desktop', desktop],
    ['mobile', mobile],
  ]) {
    await page.goto(url, { waitUntil: 'networkidle', timeout: 60_000 })
    await page.waitForTimeout(400)
    await page.screenshot({
      path: path.join(outDir, `${name}-${tag}.png`),
      fullPage: true,
    })
  }
}

await browser.close()
console.log(JSON.stringify({ base, outDir, files: fs.readdirSync(outDir).sort() }))