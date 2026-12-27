import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const first = process.argv[2] ?? ''
const second = process.argv[3] ?? ''
const base = (first.startsWith('http') ? first : second || captureWebOrigin()).replace(/\/$/, '')
const out = first.startsWith('http') ? second || process.env.THEME_OUT : first
if (!out) {
  console.error('Usage: node scripts/theme-02-capture.mjs <output-dir> [baseURL]')
  process.exit(1)
}
fs.mkdirSync(out, { recursive: true })

const viewports = [
  { tag: '1920x1080', viewport: { width: 1920, height: 1080 } },
  { tag: '1440x900', viewport: { width: 1440, height: 900 } },
  { tag: '1366x768', viewport: { width: 1366, height: 768 } },
  { tag: '768x1024', viewport: { width: 768, height: 1024 } },
  { tag: '390x844', viewport: { width: 390, height: 844 } },
  { tag: '360x800', viewport: { width: 360, height: 800 } },
]

const browser = await chromium.launch()
for (const vp of viewports) {
  const context = await browser.newContext({ viewport: vp.viewport })
  const page = await context.newPage()
  await page.goto(`${base}/`, { waitUntil: 'domcontentloaded', timeout: 60000 })
  if (vp.tag === '1440x900') {
    await page.waitForTimeout(180)
    await page.screenshot({ path: path.join(out, 'home-1440x900-mid-motion.png'), fullPage: false })
  }
  await page.waitForTimeout(900)
  await page.screenshot({ path: path.join(out, `home-${vp.tag}.png`), fullPage: true })
  await context.close()
}

const reduced = await browser.newContext({
  viewport: { width: 1440, height: 900 },
  reducedMotion: 'reduce',
})
const still = await reduced.newPage()
await still.goto(`${base}/`, { waitUntil: 'domcontentloaded', timeout: 60000 })
await still.screenshot({ path: path.join(out, 'home-1440x900-reduced-motion.png'), fullPage: false })
await reduced.close()
await browser.close()
console.log('captured to', out)
