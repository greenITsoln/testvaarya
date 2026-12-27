import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const first = process.argv[2] ?? ''
const second = process.argv[3] ?? ''
const base = (first.startsWith('http') ? first : second || captureWebOrigin()).replace(/\/$/, '')
const out = first.startsWith('http') ? second || process.env.THEME_OUT : first
if (!out) {
  console.error('Usage: node scripts/theme-01-capture.mjs <output-dir> [baseURL]')
  process.exit(1)
}
fs.mkdirSync(out, { recursive: true })

const authViewports = [
  { tag: '1920x1080', viewport: { width: 1920, height: 1080 } },
  { tag: '1440x900', viewport: { width: 1440, height: 900 } },
  { tag: '1366x768', viewport: { width: 1366, height: 768 } },
  { tag: '768x1024', viewport: { width: 768, height: 1024 } },
  { tag: '390x844', viewport: { width: 390, height: 844 } },
  { tag: '360x800', viewport: { width: 360, height: 800 } },
]

const authRoutes = [
  { name: 'company-register', path: '/login/company' },
  { name: 'company-register-live', path: '/login/company?live=1' },
  { name: 'recipient-login', path: '/login/recipient' },
  { name: 'admin-login', path: '/internal/admin/login' },
  { name: 'admin-recovery', path: '/internal/admin/recovery' },
  { name: 'login-help', path: '/login/help' },
]

const regression = [
  { name: 'home', path: '/' },
  { name: 'catalogue', path: '/gifts' },
  { name: 'company-dashboard', path: '/app/company', prime: 'owner' },
  { name: 'campaign-wizard', path: '/app/company/campaigns/new', prime: 'owner' },
  { name: 'employee', path: '/app/demo/employee' },
  { name: 'admin-orders', path: '/app/demo/admin/orders', prime: 'owner' },
]

async function primeOwner(page) {
  await page.goto(`${base}/login/company`, { waitUntil: 'domcontentloaded', timeout: 60000 })
  const owner = page.getByTestId('sample-owner')
  if (await owner.count()) {
    await owner.click()
    await page.waitForURL(/\/app\/company/, { timeout: 15000 })
  }
}

async function measureRegister(page) {
  return page.evaluate(() => {
    const form = document.querySelector('.stack-form')
    const labels = form ? [...form.querySelectorAll('label')] : []
    const fields = labels.map((label) => {
      const text = [...label.childNodes].find((node) => node.nodeType === Node.TEXT_NODE && node.textContent?.trim())
      const input = label.querySelector('input, select, textarea')
      const labelBox = text ? document.createRange() : null
      if (labelBox && text) {
        labelBox.selectNodeContents(text)
      }
      const labelRect = labelBox?.getBoundingClientRect()
      const inputRect = input?.getBoundingClientRect()
      return {
        name: label.textContent?.trim().slice(0, 40) ?? '',
        labelToInput: labelRect && inputRect ? Math.round(inputRect.top - labelRect.bottom) : null,
        inputHeight: inputRect ? Math.round(inputRect.height) : null,
      }
    })
    const boxes = labels.map((label) => label.getBoundingClientRect())
    const gaps = []
    for (let i = 1; i < boxes.length; i += 1) {
      if (Math.abs(boxes[i].top - boxes[i - 1].top) < 4) continue
      gaps.push(Math.round(boxes[i].top - boxes[i - 1].bottom))
    }
    const submit = form?.querySelector('button[type="submit"]')?.getBoundingClientRect()
    const consent = form?.querySelector('.checkbox-row')?.getBoundingClientRect()
    const utility = document.querySelector('.auth-utility, .demo-shortcuts')?.getBoundingClientRect()
    const primary = form?.querySelector('.btn--primary')?.getBoundingClientRect()
    return {
      overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      fieldGaps: gaps,
      fields,
      consentToSubmit: consent && submit ? Math.round(submit.top - consent.bottom) : null,
      submitToUtility: submit && utility ? Math.round(utility.top - submit.bottom) : null,
      primaryHeight: primary ? Math.round(primary.height) : null,
    }
  })
}

const browser = await chromium.launch()
const measures = []

for (const vp of authViewports) {
  const context = await browser.newContext({ viewport: vp.viewport })
  const page = await context.newPage()
  for (const route of authRoutes) {
    await page.goto(base + route.path, { waitUntil: 'domcontentloaded', timeout: 60000 })
    await page.waitForTimeout(250)
    await page.screenshot({ path: path.join(out, `${route.name}-${vp.tag}.png`), fullPage: true })
    if (route.name === 'company-register' || route.name === 'company-register-live') {
      measures.push({ route: route.name, viewport: vp.tag, ...(await measureRegister(page)) })
    }
  }
  await context.close()
}

const desktop = { tag: '1440x900', viewport: { width: 1440, height: 900 } }
const mobile = { tag: '390x844', viewport: { width: 390, height: 844 } }
for (const vp of [desktop, mobile]) {
  const context = await browser.newContext({ viewport: vp.viewport })
  const page = await context.newPage()
  let primed = false
  for (const route of regression) {
    if (route.prime === 'owner' && !primed) {
      await primeOwner(page)
      primed = true
    }
    await page.goto(base + route.path, { waitUntil: 'domcontentloaded', timeout: 60000 })
    await page.waitForTimeout(250)
    await page.screenshot({ path: path.join(out, `${route.name}-${vp.tag}.png`), fullPage: true })
  }
  await context.close()
}

fs.writeFileSync(path.join(out, 'spacing.json'), JSON.stringify(measures, null, 2))
await browser.close()
console.log('captured to', out)
