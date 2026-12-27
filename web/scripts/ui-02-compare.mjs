import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('..')
const out = path.join(root, 'artifacts/ui-02/comparison')
fs.mkdirSync(out, { recursive: true })

const pairs = [
  ['P01-home', 'private/screens/P01.png', 'artifacts/ui-02/after/P01-home-1440x900.png'],
  ['P02-catalogue', 'private/screens/P02.png', 'artifacts/ui-02/after/P02-gifts-1440x900.png'],
  ['P03-detail', 'private/screens/P03.png', 'artifacts/ui-02/after/P03-detail-1440x900.png'],
  ['P06-how', 'private/screens/P06.png', 'artifacts/ui-02/after/P06-how-1440x900.png'],
  ['P08-faq', 'private/screens/P08.png', 'artifacts/ui-02/after/P08-faq-1440x900.png'],
  ['P09-enquiry', 'private/screens/P09.png', 'artifacts/ui-02/after/P09-enquiry-1440x900.png'],
  ['M01-mobile-home', 'private/screens/M01.png', 'artifacts/ui-02/after/P01-home-390x844.png'],
]

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1480, height: 900 } })
for (const [name, leftRel, rightRel] of pairs) {
  const left = path.join(root, leftRel)
  const right = path.join(root, rightRel)
  const html = `<!doctype html><meta charset="utf-8"><title>${name}</title>
  <style>
    body{margin:0;background:#111;color:#fff;font:14px sans-serif}
    h1{margin:12px 16px;font-size:16px}
    .row{display:flex;gap:8px;align-items:flex-start;padding:0 8px 16px}
    figure{margin:0;width:720px}
    img{width:720px;height:auto;background:#fff;display:block}
    figcaption{padding:6px 0}
  </style>
  <h1>${name} — left reference, right React</h1>
  <div class="row">
    <figure><figcaption>Reference</figcaption><img src="file:///${left.replace(/\\/g, '/')}"></figure>
    <figure><figcaption>React</figcaption><img src="file:///${right.replace(/\\/g, '/')}"></figure>
  </div>`
  const file = path.join(out, `${name}.html`)
  fs.writeFileSync(file, html)
  await page.goto('file:///' + file.replace(/\\/g, '/'), { waitUntil: 'networkidle' })
  await page.screenshot({ path: path.join(out, `${name}.png`), fullPage: true })
}
await browser.close()
console.log('comparisons', pairs.length)
