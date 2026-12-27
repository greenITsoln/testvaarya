import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const out = path.resolve(process.argv[2] || '../artifacts/ui-03/after')
const base = (process.argv[3] || captureWebOrigin()).replace(/\/$/, '')
const demoOtp = process.env.DEMO_OTP || '824193'

fs.mkdirSync(out, { recursive: true })

const viewports = [
  { tag: '1440x900', viewport: { width: 1440, height: 900 } },
  { tag: '390x844', viewport: { width: 390, height: 844 } },
]

async function demoLogin(page) {
  await page.goto(`${base}/login/company`)
  await page.getByLabel('Company legal name').fill('UI Capture LLP')
  await page.getByLabel('HR contact name').fill('Capture User')
  await page.getByLabel('Work email').fill('ui@capture.example')
  await page.getByLabel('Phone').fill('9000000011')
  await page.getByRole('checkbox').check()
  await page.getByRole('button', { name: /send verification code/i }).click()
  await page.getByLabel('Verification code').fill(demoOtp)
  await page.getByTestId('verify-otp').click()
  await page.waitForURL(/\/app\/company/)
}

const shots = [
  { name: 'H01-dashboard', path: '/app/company', setup: demoLogin },
  {
    name: 'H03-campaigns',
    path: '/app/company/campaigns',
    setup: async (page) => {
      await demoLogin(page)
      await page.goto(`${base}/app/company/campaigns`)
    },
  },
  {
    name: 'W01-wizard',
    path: null,
    setup: async (page) => {
      await demoLogin(page)
      await page.getByTestId('start-campaign').click()
      await page.waitForURL(/wizard/)
    },
  },
]

const browser = await chromium.launch()
const errors = []
for (const vp of viewports) {
  for (const shot of shots) {
    const context = await browser.newContext({ viewport: vp.viewport })
    const page = await context.newPage()
    try {
      await shot.setup(page)
      if (shot.path) {
        await page.goto(base + shot.path, { waitUntil: 'networkidle', timeout: 60000 })
      }
      await page.screenshot({ path: path.join(out, `${shot.name}-${vp.tag}.png`), fullPage: true })
    } catch (reason) {
      errors.push(`${shot.name} ${vp.tag} ${reason}`)
    }
    await context.close()
  }
}
await browser.close()
fs.writeFileSync(path.join(out, 'capture-notes.txt'), errors.join('\n') || 'none')
console.log('ui-03 capture done', errors.length)