import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { captureWebOrigin } from './dev-ports.mjs'

const out = path.resolve(process.argv[2] || '../artifacts/ui-04/after')
const base = (process.argv[3] || captureWebOrigin()).replace(/\/$/, '')
fs.mkdirSync(out, { recursive: true })

const viewports = [
  { tag: '1440x900', viewport: { width: 1440, height: 900 } },
  { tag: '390x844', viewport: { width: 390, height: 844 } },
]

async function demoEmployee(page) {
  await page.goto(`${base}/app/demo/employee`)
  await page.getByLabel('Work email').fill('person1@example.com')
  await page.getByRole('button', { name: /send code/i }).click()
  await page.getByLabel('Verification code').fill('824193')
  await page.getByRole('button', { name: /verify and continue/i }).click()
}

const shots = [
  {
    name: 'R02-collection-demo',
    run: async (page) => {
      await demoEmployee(page)
    },
  },
  {
    name: 'A01-overview',
    run: async (page) => {
      await page.goto(`${base}/internal/admin/overview`)
    },
  },
  {
    name: 'A10-orders',
    run: async (page) => {
      await page.goto(`${base}/internal/admin/orders`)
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
      await shot.run(page)
      await page.waitForTimeout(400)
      await page.screenshot({ path: path.join(out, `${shot.name}-${vp.tag}.png`), fullPage: true })
    } catch (reason) {
      errors.push(`${shot.name} ${vp.tag} ${reason}`)
    }
    await context.close()
  }
}
await browser.close()
fs.writeFileSync(path.join(out, 'capture-notes.txt'), errors.join('\n') || 'none')
console.log('ui-04 capture', errors.length)