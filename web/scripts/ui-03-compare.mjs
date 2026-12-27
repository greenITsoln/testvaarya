import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('..')
const out = path.join(root, 'artifacts/ui-03/comparison')
fs.mkdirSync(out, { recursive: true })

const pairs = [
  ['H01-dashboard', 'private/screens/H01.png', 'artifacts/ui-03/after/H01-dashboard-1440x900.png'],
  ['H03-campaigns', 'private/screens/H03.png', 'artifacts/ui-03/after/H03-campaigns-1440x900.png'],
  ['W01-wizard', 'private/screens/W01.png', 'artifacts/ui-03/after/W01-wizard-1440x900.png'],
  ['M02-mobile-dashboard', 'private/screens/M02.png', 'artifacts/ui-03/after/H01-dashboard-390x844.png'],
]

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1480, height: 900 } })
const notes = []
for (const [name, leftRel, rightRel] of pairs) {
  const left = path.join(root, leftRel)
  const right = path.join(root, rightRel)
  if (!fs.existsSync(left)) {
    notes.push(`MISSING ref ${leftRel}`)
    continue
  }
  if (!fs.existsSync(right)) {
    notes.push(`MISSING after ${rightRel}`)
    continue
  }
  const html = `<!doctype html><meta charset="utf-8"><title>${name}</title>
  <style>
    body{margin:0;background:#111;color:#fff;font:14px sans-serif}
    h1{margin:12px 16px;font-size:16px}
    .row{display:flex;gap:8px;align-items:flex-start;padding:0 8px 16px}
    figure{margin:0;width:720px}
    img{width:720px;height:auto;background:#fff;display:block}
    figcaption{padding:6px 0}
  </style>
  <h1>${name} — left reference, right app</h1>
  <div class="row">
    <figure><figcaption>Reference</figcaption><img src="file:///${left.replace(/\\/g, '/')}"></figure>
    <figure><figcaption>Application</figcaption><img src="file:///${right.replace(/\\/g, '/')}"></figure>
  </div>`
  const file = path.join(out, `${name}.html`)
  fs.writeFileSync(file, html)
  await page.goto('file:///' + file.replace(/\\/g, '/'), { waitUntil: 'networkidle' })
  await page.screenshot({ path: path.join(out, `${name}.png`), fullPage: true })
}
await browser.close()
fs.writeFileSync(path.join(out, 'compare-notes.txt'), notes.join('\n') || 'ok')
console.log(notes.join('\n') || 'ok')