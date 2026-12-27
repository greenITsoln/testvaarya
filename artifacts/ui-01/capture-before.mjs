import { chromium } from '@playwright/test'
import path from 'node:path'

const out = process.argv[2]
const base = (process.argv[3] || 'http://127.0.0.1:5199').replace(/\/$/, '')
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
  { tag: '390x844', viewport: { width: 390, height: 844 } },
]

const browser = await chromium.launch()
for (const vp of viewports) {
  const context = await browser.newContext({ viewport: vp.viewport })
  const page = await context.newPage()
  for (const r of routes) {
    await page.goto(base + r.path, { waitUntil: 'domcontentloaded', timeout: 60000 })
    await page.waitForTimeout(250)
    await page.screenshot({ path: path.join(out, `${r.name}-${vp.tag}.png`), fullPage: true })
  }
  await context.close()
}
await browser.close()
console.log('captured', routes.length * viewports.length)
