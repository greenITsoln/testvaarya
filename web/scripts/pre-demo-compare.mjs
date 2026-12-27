import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('..')
const out = path.join(root, 'artifacts/pre-demo/comparison')
const actualDir = path.join(root, 'artifacts/pre-demo/actual')
fs.mkdirSync(out, { recursive: true })

const pairs = [
  ['H04', 'H04-1440x900.png'],
  ['H05', 'H05-1440x900.png'],
  ['A18', 'A18-1440x900.png'],
  ['A29', 'A29-1440x900.png'],
  ['A10', 'A10-1440x900.png'],
  ['W02', 'W02-1440x900.png'],
  ['W03', 'W03-1440x900.png'],
  ['R02', 'R02-1440x900.png'],
]

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1480, height: 920 } })
const notes = []

for (const [name, actualFile] of pairs) {
  const left = path.join(root, 'private/screens', `${name}.png`)
  const right = path.join(actualDir, actualFile)
  if (!fs.existsSync(left) || !fs.existsSync(right)) {
    notes.push(`skip ${name} missing ${!fs.existsSync(left) ? 'reference' : actualFile}`)
    continue
  }
  const relL = path.relative(out, left).replace(/\\/g, '/')
  const relR = path.relative(out, right).replace(/\\/g, '/')
  const html = `<!doctype html><meta charset="utf-8"><title>${name}</title>
<style>body{margin:0;background:#1a1a1a;color:#faf8f2;font:14px "DM Sans",sans-serif}
h1{margin:12px 16px;font-size:16px}.row{display:flex;gap:8px;padding:0 8px 16px}
figure{margin:0;width:720px}img{width:720px;height:auto;background:#fff;display:block}
figcaption{padding:6px 0;opacity:.85}</style>
<h1>${name} — reference (left) · current (right)</h1>
<div class="row">
<figure><img src="${relL}" alt="reference"><figcaption>Reference</figcaption></figure>
<figure><img src="${relR}" alt="actual"><figcaption>Captured ${new Date().toISOString().slice(0, 10)}</figcaption></figure>
</div>`
  await page.setContent(html)
  await page.screenshot({ path: path.join(out, `${name}.png`), fullPage: true })
}

await browser.close()
fs.writeFileSync(path.join(out, 'notes.txt'), notes.join('\n') || 'ok')
console.log('pre-demo compare', pairs.length - notes.length, 'notes', notes.length)