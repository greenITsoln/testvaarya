import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('..')
const out = path.join(root, 'artifacts/ui-04/comparison')
fs.mkdirSync(out, { recursive: true })

const pairs = [
  ['R02-collection', 'private/screens/R02.png', 'artifacts/ui-04/after/R02-collection-demo-1440x900.png'],
  ['A01-overview', 'private/screens/A01.png', 'artifacts/ui-04/after/A01-overview-1440x900.png'],
  ['A10-orders', 'private/screens/A10.png', 'artifacts/ui-04/after/A10-orders-1440x900.png'],
  ['M03-mobile', 'private/screens/M03.png', 'artifacts/ui-04/after/R02-collection-demo-390x844.png'],
]

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1480, height: 900 } })
const notes = []
for (const [name, leftRel, rightRel] of pairs) {
  const left = path.join(root, leftRel)
  const right = path.join(root, rightRel)
  if (!fs.existsSync(left)) notes.push(`MISSING ref ${leftRel}`)
  if (!fs.existsSync(right)) notes.push(`MISSING after ${rightRel}`)
  if (!fs.existsSync(left) || !fs.existsSync(right)) continue
  const html = `<!doctype html><meta charset="utf-8"><title>${name}</title>
<style>body{margin:0;background:#111;color:#fff;font:14px sans-serif}h1{margin:12px 16px;font-size:16px}.row{display:flex;gap:8px;padding:0 8px 16px}img{width:720px;height:auto;background:#fff}</style>
<h1>${name}</h1><div class="row">
<figure><figcaption>Reference</figcaption><img src="file:///${left.replace(/\\/g, '/')}"></figure>
<figure><figcaption>App</figcaption><img src="file:///${right.replace(/\\/g, '/')}"></figure></div>`
  const file = path.join(out, `${name}.html`)
  fs.writeFileSync(file, html)
  await page.goto('file:///' + file.replace(/\\/g, '/'), { waitUntil: 'networkidle' })
  await page.screenshot({ path: path.join(out, `${name}.png`), fullPage: true })
}
await browser.close()
fs.writeFileSync(path.join(out, 'notes.txt'), notes.join('\n') || 'ok')
console.log(notes.join('\n') || 'ok')