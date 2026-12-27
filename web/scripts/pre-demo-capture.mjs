import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const root = path.resolve('..')
const outActual = path.join(root, 'artifacts/pre-demo/actual')
const outMobile = path.join(root, 'artifacts/pre-demo/mobile')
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
  await page.getByTestId('sample-owner').click()
  await expectCompany(page)
}

async function expectCompany(page) {
  await page.waitForURL(/\/app\/company/)
}

async function liveCampaign(page) {
  await demoLogin(page)
  await page.getByTestId('new-campaign').first().click()
  await page.getByTestId('sample-campaign').click()
  await page.getByTestId('submit-quote').click()
  await page.getByRole('button', { name: /open simulated checkout/i }).click()
  await page.getByTestId('simulate-capture').click()
  await page.waitForURL(/confirmed/)
}

async function shot(page, id, vp, folder) {
  const file = `${id}-${vp}.png`
  await page.screenshot({ path: path.join(folder, file), fullPage: true })
  return file
}

/** @type {{ id: string, desktop?: boolean, mobile?: boolean, run: (page: import('@playwright/test').Page) => Promise<void> }[]} */
const shots = [
  { id: 'W02', desktop: true, run: async (page) => {
    await demoLogin(page)
    await page.getByTestId('start-campaign').click()
    await page.getByTestId('wizard-w02').waitFor({ state: 'visible' }).catch(async () => {
      await page.getByLabel('Campaign name').fill('Branding step')
      await page.getByRole('button', { name: /save and continue/i }).click()
    })
  }},
  { id: 'W03', desktop: true, run: async (page) => {
    await demoLogin(page)
    await page.getByTestId('start-campaign').click()
    await page.getByLabel('Campaign name').fill('Recipient step')
    await page.getByRole('button', { name: /save and continue/i }).click()
    await page.getByTestId('load-sample-recipients').click()
    await page.getByTestId('wizard-w03').waitFor()
  }},
  { id: 'H04', desktop: true, mobile: true, run: async (page) => {
    await liveCampaign(page)
    const url = page.url()
    const id = url.match(/campaigns\/([^/]+)/)?.[1]
    if (!id) throw new Error('no campaign id')
    await page.goto(`${base}/app/company/campaigns/${id}`)
  }},
  { id: 'H05', desktop: true, run: async (page) => {
    await liveCampaign(page)
    const url = page.url()
    const id = url.match(/campaigns\/([^/]+)/)?.[1]
    if (!id) throw new Error('no campaign id')
    await page.goto(`${base}/app/company/campaigns/${id}?tab=recipients`)
  }},
  { id: 'A18', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/support`) },
  { id: 'A29', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/communications`) },
  { id: 'A10', desktop: true, run: async (page) => page.goto(`${base}/internal/admin/orders`) },
  { id: 'R02', desktop: true, run: async (page) => {
    await page.goto(`${base}/app/demo/employee`)
    await page.getByLabel('Work email').fill('person1@example.com')
    await page.getByRole('button', { name: /send code/i }).click()
    await page.getByLabel('Verification code').fill(demoOtp)
    await page.getByRole('button', { name: /verify and continue/i }).click()
  }},
]

const browser = await chromium.launch()
const results = []

for (const item of shots) {
  if (item.desktop) {
    const context = await browser.newContext({ viewport: desktopVp })
    const page = await context.newPage()
    try {
      await item.run(page)
      await settle(page)
      const file = await shot(page, item.id, '1440x900', outActual)
      results.push({ id: item.id, vp: '1440x900', file, ok: true })
    } catch (reason) {
      results.push({ id: item.id, vp: '1440x900', ok: false, error: String(reason) })
    }
    await context.close()
  }
  if (item.mobile) {
    const context = await browser.newContext({ viewport: mobileVp })
    const page = await context.newPage()
    try {
      await item.run(page)
      await settle(page)
      const file = await shot(page, item.id, '390x844', outMobile)
      results.push({ id: item.id, vp: '390x844', file, ok: true })
    } catch (reason) {
      results.push({ id: item.id, vp: '390x844', ok: false, error: String(reason) })
    }
    await context.close()
  }
}

await browser.close()
fs.writeFileSync(path.join(root, 'artifacts/pre-demo/capture-results.json'), JSON.stringify(results, null, 2))
console.log('pre-demo capture', results.filter((r) => r.ok).length, '/', results.length)