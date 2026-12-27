import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('..')
const beforeDir = path.join(root, 'artifacts/theme-03/before')
const afterDir = path.join(root, 'artifacts/theme-03/after')
const outDir = path.join(root, 'artifacts/theme-03/comparison')
fs.mkdirSync(outDir, { recursive: true })

const screens = [
  ['H01', 'private/screens/H01.png'],
  ['H04', 'private/screens/H04.png'],
  ['H05', 'private/screens/H05.png'],
  ['H17', 'private/screens/H17.png'],
  ['H21', 'private/screens/H21.png'],
  ['W01', 'private/screens/W01.png'],
  ['W04', 'private/screens/W04.png'],
  ['W05', 'private/screens/W05.png'],
  ['W09', 'private/screens/W09.png'],
  ['R01', 'private/screens/R01.png'],
  ['R02', 'private/screens/R02.png'],
  ['R03', 'private/screens/R03.png'],
  ['R04', 'private/screens/R04.png'],
  ['R06', 'private/screens/R06.png'],
  ['A01', 'private/screens/A01.png'],
  ['A10', 'private/screens/A10.png'],
  ['A18', 'private/screens/A18.png'],
  ['A29', 'private/screens/A29.png'],
  ['M02', 'private/screens/M02.png'],
  ['M03', 'private/screens/M03.png'],
]

const mobile = new Set(['M02', 'M03'])
const notes = []

const rows = screens.map(([id, refRel]) => {
  const ref = path.join(root, refRel)
  const vp = mobile.has(id) ? '390x844' : '1440x900'
  const before = path.join(beforeDir, `${id}-${vp}.png`)
  const after = path.join(afterDir, `${id}-${vp}.png`)
  const refOk = fs.existsSync(ref)
  const beforeOk = fs.existsSync(before)
  const afterOk = fs.existsSync(after)
  if (!beforeOk) notes.push(`${id}: missing before`)
  if (!afterOk) notes.push(`${id}: missing after`)
  if (!refOk) notes.push(`${id}: missing reference`)
  const relRef = refOk ? path.relative(outDir, ref).replace(/\\/g, '/') : ''
  const relBefore = beforeOk ? path.relative(outDir, before).replace(/\\/g, '/') : ''
  const relAfter = afterOk ? path.relative(outDir, after).replace(/\\/g, '/') : ''
  return { id, refOk, beforeOk, afterOk, relRef, relBefore, relAfter }
})

const html = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <title>THEME-03 comparison</title>
  <style>
    :root { color-scheme: light dark; }
    body { margin: 0; font: 14px "DM Sans", system-ui, sans-serif; background: #1c2119; color: #faf8f2; }
    header { padding: 1.25rem 1.5rem; border-bottom: 1px solid rgb(250 248 242 / 12%); }
    h1 { font-family: "Cormorant Garamond", Georgia, serif; margin: 0 0 0.35rem; font-size: 1.65rem; }
    p.meta { margin: 0; opacity: 0.8; font-size: 0.85rem; }
    .grid { display: grid; gap: 1.5rem; padding: 1.25rem 1.5rem 2.5rem; }
    section { background: rgb(255 255 255 / 4%); border: 1px solid rgb(250 248 242 / 10%); border-radius: 12px; padding: 1rem; }
    section h2 { margin: 0 0 0.75rem; font-size: 1rem; letter-spacing: 0.04em; text-transform: uppercase; }
  .row { display: flex; flex-wrap: wrap; gap: 0.75rem; }
  figure { margin: 0; flex: 1 1 280px; max-width: 460px; }
  figcaption { font-size: 0.72rem; opacity: 0.75; padding: 0.35rem 0; }
  img { width: 100%; height: auto; display: block; background: #faf8f2; border-radius: 6px; }
  .missing { padding: 2rem; text-align: center; opacity: 0.6; font-style: italic; background: rgb(0 0 0 / 20%); border-radius: 6px; }
  ul.notes { margin: 0.75rem 1.5rem 0; font-size: 0.8rem; opacity: 0.85; }
  </style>
</head>
<body>
  <header>
    <h1>THEME-03 — before · after · reference</h1>
    <p class="meta">Generated ${new Date().toISOString().slice(0, 19)} · Ivory / olive premium workspace and gifting</p>
  </header>
  ${notes.length ? `<ul class="notes">${notes.map((n) => `<li>${n}</li>`).join('')}</ul>` : ''}
  <div class="grid">
${rows
  .map((row) => {
    const cell = (label, rel, ok) =>
      ok
        ? `<figure><img src="${rel}" alt="${row.id} ${label}" loading="lazy" /><figcaption>${label}</figcaption></figure>`
        : `<figure><div class="missing">${label} unavailable</div></figure>`
    return `<section id="${row.id}">
      <h2>${row.id}</h2>
      <div class="row">
        ${cell('Reference', row.relRef, row.refOk)}
        ${cell('Before', row.relBefore, row.beforeOk)}
        ${cell('After', row.relAfter, row.afterOk)}
      </div>
    </section>`
  })
  .join('\n')}
  </div>
</body>
</html>
`

fs.writeFileSync(path.join(outDir, 'index.html'), html)
fs.writeFileSync(path.join(outDir, 'notes.txt'), notes.join('\n') || 'ok')
console.log('theme-03 compare', rows.filter((r) => r.afterOk).length, 'after shots', notes.length, 'notes')