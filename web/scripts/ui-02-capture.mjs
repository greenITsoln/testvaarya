import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const out = path.resolve(process.argv[2] || '../artifacts/ui-02/after')
const base = (process.argv[3] || captureWebOrigin()).replace(/\/$/, '')
fs.mkdirSync(out, { recursive: true })

const routes = [
  { name: 'P01-home', path: '/' },
  { name: 'P02-gifts', path: '/gifts' },
  { name: 'P03-detail', path: '/gifts/lucknow-treats-trio' },
  { name: 'P06-how', path: '/how' },
  { name: 'P07-why', path: '/why' },
  { name: 'P08-faq', path: '/faq' },
  { name: 'P09-enquiry', path: '/enquiry' },
  { name: 'P10-terms', path: '/legal/terms' },
  { name: 'P11-login-help', path: '/login/help' },
]

const viewports = [
  { tag: '1440x900', viewport: { width: 1440, height: 900 } },
  { tag: '1366x768', viewport: { width: 1366, height: 768 } },
  { tag: '768x1024', viewport: { width: 768, height: 1024 } },
  { tag: '390x844', viewport: { width: 390, height: 844 } },
  { tag: '360x800', viewport: { width: 360, height: 800 } },
]

const browser = await chromium.launch()
const errors = []
for (const vp of viewports) {
  const context = await browser.newContext({ viewport: vp.viewport })
  const page = await context.newPage()
  page.on('pageerror', (error) => errors.push(`${vp.tag} ${error.message}`))
  page.on('console', (msg) => {
    if (msg.type() === 'error') errors.push(`${vp.tag} console ${msg.text()}`)
  })
  for (const route of routes) {
    const failed = []
    page.on('requestfailed', (request) => {
      failed.push(request.url())
    })
    await page.goto(base + route.path, { waitUntil: 'networkidle', timeout: 60000 })
    await page.screenshot({
      path: path.join(out, `${route.name}-${vp.tag}.png`),
      fullPage: true,
    })
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1)
    if (overflow) errors.push(`${route.name} ${vp.tag} horizontal overflow`)
    if (failed.length) errors.push(`${route.name} ${vp.tag} failed ${failed.join(',')}`)
  }
  await context.close()
}
await browser.close()
fs.writeFileSync(path.join(out, 'capture-notes.txt'), errors.join('\n') || 'none')
console.log('captured', routes.length * viewports.length, 'notes', errors.length)
