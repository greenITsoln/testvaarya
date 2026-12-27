import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const root = path.resolve('..')
const outActual = path.join(root, 'artifacts/ui-05/actual')
const outMobile = path.join(root, 'artifacts/ui-05/mobile')
const base = (process.argv[2] || captureWebOrigin()).replace(/\/$/, '')
const demoOtp = process.env.DEMO_OTP || '824193'

for (const dir of [outActual, outMobile]) fs.mkdirSync(dir, { recursive: true })

const desktopVp = { width: 1440, height: 900 }
const mobileVp = { width: 390, height: 844 }

async function settle(page) {
  await page.evaluate(() => document.fonts?.ready)
  await page.waitForTimeout(350)
}

async function demoLogin(page) {
  await page.goto(`${base}/login/company`)
  await page.getByLabel('Company legal name').fill('UI05 Audit LLP')
  await page.getByLabel('HR contact name').fill('Audit HR')
  await page.getByLabel('Work email').fill('ui05@audit.example')
  await page.getByLabel('Phone').fill('9000000055')
  await page.getByRole('checkbox').check()
  await page.getByRole('button', { name: /send verification code/i }).click()
  await page.getByLabel('Verification code').fill(demoOtp)
  await page.getByTestId('verify-otp').click()
  await page.waitForURL(/\/app\/company/)
}

async function demoEmployee(page) {
  await page.goto(`${base}/app/demo/employee`)
  await page.getByLabel('Work email').fill('person1@example.com')
  await page.getByRole('button', { name: /send code/i }).click()
  await page.getByLabel('Verification code').fill(demoOtp)
  await page.getByRole('button', { name: /verify and continue/i }).click()
}

/** @type {{ id: string, desktop?: boolean, mobile?: boolean, run: (page: import('@playwright/test').Page) => Promise<void> }[]} */
const shots = [
  { id: 'P01', desktop: true, mobile: true, run: async (page) => page.goto(`${base}/`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P02', desktop: true, run: async (page) => page.goto(`${base}/gifts`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P03', desktop: true, run: async (page) => page.goto(`${base}/gifts/lucknow-treats-trio`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P06', desktop: true, run: async (page) => page.goto(`${base}/how`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P07', desktop: true, run: async (page) => page.goto(`${base}/why`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P08', desktop: true, run: async (page) => page.goto(`${base}/faq`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P09', desktop: true, run: async (page) => page.goto(`${base}/enquiry`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P10', desktop: true, run: async (page) => page.goto(`${base}/legal/terms`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'P11', desktop: true, run: async (page) => page.goto(`${base}/login/help`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'L01', desktop: true, run: async (page) => page.goto(`${base}/login/company`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'L03', desktop: true, run: async (page) => page.goto(`${base}/login/recipient`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'L04', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/login`, { waitUntil: 'networkidle', timeout: 60000 }) },
  {
    id: 'H01',
    desktop: true,
    run: async (page) => {
      await demoLogin(page)
      await settle(page)
    },
  },
  {
    id: 'H03',
    desktop: true,
    run: async (page) => {
      await demoLogin(page)
      await page.goto(`${base}/app/company/campaigns`, { waitUntil: 'networkidle', timeout: 60000 })
    },
  },
  {
    id: 'W01',
    desktop: true,
    run: async (page) => {
      await demoLogin(page)
      await page.getByTestId('start-campaign').click()
      await page.waitForURL(/wizard/)
    },
  },
  {
    id: 'M02',
    mobile: true,
    run: async (page) => {
      await demoLogin(page)
      await settle(page)
    },
  },
  {
    id: 'R02',
    desktop: true,
    mobile: true,
    run: async (page) => {
      await demoEmployee(page)
      await settle(page)
    },
  },
  { id: 'A01', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/overview`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'A07', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/catalogue`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'A10', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/orders`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'A18', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/support`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'A20', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/enquiries`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'A23', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/settings`, { waitUntil: 'networkidle', timeout: 60000 }) },
  { id: 'A29', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/communications`, { waitUntil: 'networkidle', timeout: 60000 }) },
]

const browser = await chromium.launch()
const results = []

for (const shot of shots) {
  if (shot.desktop) {
    const context = await browser.newContext({ viewport: desktopVp })
    const page = await context.newPage()
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    try {
      await shot.run(page)
      await settle(page)
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 2)
      const file = `${shot.id}-1440x900.png`
      await page.screenshot({ path: path.join(outActual, file), fullPage: true })
      const fonts = await page.evaluate(() => {
        const h1 = document.querySelector('h1')
        const body = document.body
        const csH = h1 ? getComputedStyle(h1).fontFamily : ''
        const csB = body ? getComputedStyle(body).fontFamily : ''
        return { heading: csH, body: csB }
      })
      results.push({ id: shot.id, vp: '1440x900', file: `actual/${file}`, overflow, errors, fonts, ok: true })
    } catch (reason) {
      results.push({ id: shot.id, vp: '1440x900', ok: false, error: String(reason) })
    }
    await context.close()
  }
  if (shot.mobile) {
    const context = await browser.newContext({ viewport: mobileVp })
    const page = await context.newPage()
    try {
      await shot.run(page)
      await settle(page)
      const mobileId = shot.id === 'P01' ? 'M01' : shot.id === 'R02' ? 'M03' : shot.id
      const file = `${mobileId}-390x844.png`
      await page.screenshot({ path: path.join(outMobile, file), fullPage: true })
      results.push({ id: mobileId, vp: '390x844', file: `mobile/${file}`, ok: true })
    } catch (reason) {
      results.push({ id: shot.id, vp: '390x844', ok: false, error: String(reason) })
    }
    await context.close()
  }
}

await browser.close()
fs.writeFileSync(path.join(root, 'artifacts/ui-05/capture-results.json'), JSON.stringify(results, null, 2))
console.log('ui-05 capture', results.filter((r) => r.ok).length, '/', results.length)