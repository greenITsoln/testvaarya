import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('..')
const out = path.join(root, 'artifacts/ui-05/comparison')
fs.mkdirSync(out, { recursive: true })

const pairs = [
  ['P01', 'private/screens/P01.png', 'artifacts/ui-05/actual/P01-1440x900.png'],
  ['P02', 'private/screens/P02.png', 'artifacts/ui-02/after/P02-gifts-1440x900.png'],
  ['P03', 'private/screens/P03.png', 'artifacts/ui-02/after/P03-detail-1440x900.png'],
  ['H01', 'private/screens/H01.png', 'artifacts/ui-05/actual/H01-1440x900.png'],
  ['H03', 'private/screens/H03.png', 'artifacts/ui-05/actual/H03-1440x900.png'],
  ['W01', 'private/screens/W01.png', 'artifacts/ui-05/actual/W01-1440x900.png'],
  ['R02', 'private/screens/R02.png', 'artifacts/ui-05/actual/R02-1440x900.png'],
  ['A01', 'private/screens/A01.png', 'artifacts/ui-05/actual/A01-1440x900.png'],
  ['A07', 'private/screens/A07.png', 'artifacts/ui-05/actual/A07-1440x900.png'],
  ['A10', 'private/screens/A10.png', 'artifacts/ui-05/actual/A10-1440x900.png'],
  ['M01', 'private/screens/M01.png', 'artifacts/ui-05/mobile/M01-390x844.png'],
  ['M02', 'private/screens/M02.png', 'artifacts/ui-05/mobile/M02-390x844.png'],
  ['M03', 'private/screens/M03.png', 'artifacts/ui-05/mobile/M03-390x844.png'],
]

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1480, height: 920 } })
const notes = []
for (const [name, leftRel, rightRel] of pairs) {
  const left = path.join(root, leftRel)
  const right = path.join(root, rightRel)
  if (!fs.existsSync(left) || !fs.existsSync(right)) {
    notes.push(`skip ${name} missing ${!fs.existsSync(left) ? leftRel : rightRel}`)
    continue
  }
  const relL = path.relative(out, left).replace(/\\/g, '/')
  const relR = path.relative(out, right).replace(/\\/g, '/')
  const html = `<!doctype html><meta charset="utf-8"><title>${name}</title>
<style>body{margin:0;background:#1a1a1a;color:#faf8f2;font:14px "DM Sans",sans-serif}
h1{margin:12px 16px;font-size:16px}.row{display:flex;gap:8px;padding:0 8px 16px}
figure{margin:0;width:720px}img{width:720px;height:auto;background:#fff;display:block}
figcaption{padding:6px 0;opacity:.85}</style>
<h1>${name} — reference (left) · React (right)</h1>
<div class="row">
<figure><img src="${relL}" alt="reference"><figcaption>Reference</figcaption></figure>
<figure><img src="${relR}" alt="actual"><figcaption>Captured ${new Date().toISOString().slice(0, 10)}</figcaption></figure>
</div>`
  await page.setContent(html)
  await page.screenshot({ path: path.join(out, `${name}.png`), fullPage: true })
}
await browser.close()
fs.writeFileSync(path.join(out, 'notes.txt'), notes.join('\n') || 'ok')
console.log('ui-05 compare', pairs.length - notes.length, 'notes', notes.length)