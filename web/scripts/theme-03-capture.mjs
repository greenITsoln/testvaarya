import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const root = path.resolve('..')
const first = process.argv[2] ?? ''
const second = process.argv[3] ?? ''
const base = (first.startsWith('http') ? first : second || captureWebOrigin()).replace(/\/$/, '')
const outDir = first.startsWith('http') ? second : first
const demoOtp = process.env.DEMO_OTP || '824193'

if (!outDir) {
  console.error('Usage: node scripts/theme-03-capture.mjs <output-dir> [baseURL]')
  process.exit(1)
}
fs.mkdirSync(outDir, { recursive: true })

const desktopVp = { width: 1440, height: 900 }
const mobileVp = { width: 390, height: 844 }

async function settle(page) {
  await page.evaluate(() => document.fonts?.ready)
  await page.waitForTimeout(400)
}

async function demoLogin(page) {
  await page.goto(`${base}/login/company`, { waitUntil: 'domcontentloaded', timeout: 60_000 })
  await page.getByTestId('sample-owner').click()
  await page.waitForURL(/\/app\/company/, { timeout: 20_000 })
}

async function liveCampaign(page) {
  await demoLogin(page)
  await page.getByTestId('new-campaign').first().click()
  await page.getByTestId('sample-campaign').click()
  await page.getByTestId('submit-quote').click()
  await page.getByRole('button', { name: /open simulated checkout/i }).click()
  await page.getByTestId('simulate-capture').click()
  await page.waitForURL(/confirmed/, { timeout: 30_000 })
}

async function markInvitesSent(page) {
  await page.evaluate(() => {
    const key = 'varyaa-demo-session-v1'
    const raw = sessionStorage.getItem(key)
    if (!raw) return
    const data = JSON.parse(raw)
    if (!Array.isArray(data.participants)) return
    for (const p of data.participants) {
      if (p.invitationStatus === 'pending') p.invitationStatus = 'sent'
    }
    sessionStorage.setItem(key, JSON.stringify(data))
  })
}

async function demoEmployee(page) {
  await liveCampaign(page)
  await markInvitesSent(page)
  await page.goto(`${base}/app/demo/employee`, { waitUntil: 'domcontentloaded', timeout: 60_000 })
  await page.getByLabel('Work email').fill('person1@example.com')
  await page.getByRole('button', { name: /send code/i }).click()
  await page.getByLabel('Verification code').fill(demoOtp)
  await page.getByRole('button', { name: /verify and continue/i }).click()
  await page.getByTestId('eligible-gifts').waitFor({ timeout: 20_000 })
}

async function employeeThrough(page, target) {
  await demoEmployee(page)
  if (target === 'R02') return
  await page.getByTestId('choose-first-gift').click()
  if (target === 'R03') {
    await settle(page)
    return
  }
  await page.getByTestId('home-address').fill('12 Residency Road')
  await page.getByTestId('home-pin').fill('226010')
  await page.getByTestId('review-choice').click()
  if (target === 'R04') {
    await settle(page)
    return
  }
  await page.getByTestId('confirm-choice').click()
  if (target === 'R06') {
    await page.getByTestId('order-reference').waitFor({ timeout: 10_000 })
  }
}

/** @type {{ id: string, desktop?: boolean, mobile?: boolean, run: (page: import('@playwright/test').Page) => Promise<void> }[]} */
const shots = [
  { id: 'H01', desktop: true, run: async (page) => demoLogin(page) },
  {
    id: 'H04',
    desktop: true,
    mobile: true,
    run: async (page) => {
      await liveCampaign(page)
      const id = page.url().match(/campaigns\/([^/]+)/)?.[1]
      if (!id) throw new Error('campaign id missing')
      await page.goto(`${base}/app/company/campaigns/${id}`, { waitUntil: 'domcontentloaded' })
    },
  },
  {
    id: 'H05',
    desktop: true,
    run: async (page) => {
      await liveCampaign(page)
      const id = page.url().match(/campaigns\/([^/]+)/)?.[1]
      if (!id) throw new Error('campaign id missing')
      await page.goto(`${base}/app/company/campaigns/${id}?tab=recipients`, { waitUntil: 'domcontentloaded' })
    },
  },
  {
    id: 'W01',
    desktop: true,
    run: async (page) => {
      await demoLogin(page)
      await page.getByTestId('start-campaign').click()
      await page.waitForURL(/wizard/, { timeout: 15_000 })
    },
  },
  {
    id: 'W04',
    desktop: true,
    run: async (page) => {
      await demoLogin(page)
      await page.getByTestId('start-campaign').click()
      await page.getByLabel('Campaign name').fill('Gift selection capture')
      await page.getByRole('button', { name: /save and continue/i }).click()
      await page.getByTestId('load-sample-recipients').click()
      await page.getByTestId('wizard-w03-continue').click()
      await page.getByTestId('wizard-w04').waitFor({ timeout: 20_000 })
    },
  },
  {
    id: 'W05',
    desktop: true,
    run: async (page) => {
      await demoLogin(page)
      await page.getByTestId('start-campaign').click()
      await page.getByLabel('Campaign name').fill('Billing capture')
      await page.getByRole('button', { name: /save and continue/i }).click()
      await page.getByTestId('load-sample-recipients').click()
      await page.getByTestId('wizard-w03-continue').click()
      await page.getByTestId('wizard-w04-continue').click()
      await page.getByTestId('wizard-w05').waitFor({ timeout: 20_000 })
    },
  },
  {
    id: 'W09',
    desktop: true,
    run: async (page) => {
      await liveCampaign(page)
      await settle(page)
    },
  },
  {
    id: 'R01',
    desktop: true,
    run: async (page) => {
      await liveCampaign(page)
      await markInvitesSent(page)
      await page.goto(`${base}/app/demo/employee`, { waitUntil: 'domcontentloaded' })
      await page.getByLabel('Work email').fill('person1@example.com')
      await page.getByRole('button', { name: /send code/i }).click()
      await page.getByLabel('Verification code').fill(demoOtp)
      await page.getByRole('button', { name: /verify and continue/i }).click()
      await page.getByTestId('eligible-gifts').waitFor({ timeout: 20_000 })
    },
  },
  { id: 'R02', desktop: true, mobile: true, run: async (page) => employeeThrough(page, 'R02') },
  { id: 'R03', desktop: true, run: async (page) => employeeThrough(page, 'R03') },
  { id: 'R04', desktop: true, run: async (page) => employeeThrough(page, 'R04') },
  { id: 'R06', desktop: true, run: async (page) => employeeThrough(page, 'R06') },
  { id: 'A01', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/overview`, { waitUntil: 'domcontentloaded' }) },
  { id: 'A10', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/orders`, { waitUntil: 'domcontentloaded' }) },
  { id: 'A18', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/support`, { waitUntil: 'domcontentloaded' }) },
  { id: 'A29', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/communications`, { waitUntil: 'domcontentloaded' }) },
  {
    id: 'M02',
    mobile: true,
    run: async (page) => {
      await demoLogin(page)
      await settle(page)
    },
  },
  { id: 'M03', mobile: true, run: async (page) => employeeThrough(page, 'R02') },
]

const browser = await chromium.launch()
const results = []

for (const shot of shots) {
  if (shot.desktop) {
    const context = await browser.newContext({ viewport: desktopVp })
    const page = await context.newPage()
    try {
      await shot.run(page)
      await settle(page)
      const file = path.join(outDir, `${shot.id}-1440x900.png`)
      await page.screenshot({ path: file, fullPage: true })
      results.push({ id: shot.id, vp: '1440x900', ok: true, file })
    } catch (reason) {
      results.push({ id: shot.id, vp: '1440x900', ok: false, error: String(reason) })
    }
    await context.close()
  }
  if (shot.mobile) {
    const context = await browser.newContext({ viewport: mobileVp })
    const page = await context.newPage()
    const mobileId = shot.id === 'H04' ? 'M02' : shot.id === 'R02' ? 'M03' : shot.id
    try {
      await shot.run(page)
      await settle(page)
      const file = path.join(outDir, `${mobileId}-390x844.png`)
      await page.screenshot({ path: file, fullPage: true })
      results.push({ id: mobileId, vp: '390x844', ok: true, file })
    } catch (reason) {
      results.push({ id: mobileId, vp: '390x844', ok: false, error: String(reason) })
    }
    await context.close()
  }
}

await browser.close()
const manifest = path.join(path.dirname(outDir), 'capture-manifest.json')
const prior = fs.existsSync(manifest) ? JSON.parse(fs.readFileSync(manifest, 'utf8')) : {}
prior[path.basename(outDir)] = results
fs.writeFileSync(manifest, JSON.stringify(prior, null, 2))
console.log('theme-03 capture', path.basename(outDir), results.filter((r) => r.ok).length, '/', results.length)