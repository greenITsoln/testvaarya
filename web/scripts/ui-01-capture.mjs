import { chromium } from '@playwright/test'
import path from 'node:path'
import fs from 'node:fs'
import { captureWebOrigin } from './dev-ports.mjs'

const out = process.argv[2]
const base = (process.argv[3] || captureWebOrigin()).replace(/\/$/, '')
fs.mkdirSync(out, { recursive: true })
const routes = [
  { name: 'home', path: '/' },
  { name: 'how', path: '/how' },
  { name: 'company-register', path: '/login/company' },
  { name: 'company-login-live', path: '/login/company?live=1' },
  { name: 'recipient-login', path: '/login/recipient' },
  { name: 'admin-login', path: '/internal/admin/login' },
  { name: 'demo-employee', path: '/app/demo/employee' },
]
const viewports = [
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
  for (const r of routes) {
    await page.goto(base + r.path, { waitUntil: 'domcontentloaded', timeout: 60000 })
    await page.waitForTimeout(200)
    await page.screenshot({ path: path.join(out, `${r.name}-${vp.tag}.png`), fullPage: true })
  }
  await context.close()
}
await browser.close()
console.log('captured', routes.length * viewports.length, 'to', out)
