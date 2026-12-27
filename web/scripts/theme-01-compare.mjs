import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(fileURLToPath(new URL('../../artifacts/theme-01', import.meta.url)))
const beforeDir = path.join(root, 'before')
const afterDir = path.join(root, 'after')
const out = path.join(root, 'comparison')
fs.mkdirSync(out, { recursive: true })

const names = fs.readdirSync(beforeDir).filter((name) => name.endsWith('.png') && fs.existsSync(path.join(afterDir, name)))
const cards = names
  .map(
    (name) => `<section><h2>${name}</h2><div class="pair"><figure><figcaption>Before</figcaption><img src="../before/${name}" alt="Before ${name}"></figure><figure><figcaption>After</figcaption><img src="../after/${name}" alt="After ${name}"></figure></div></section>`,
  )
  .join('')

const html = `<!doctype html><meta charset="utf-8"><title>THEME-01 comparison</title><style>body{margin:0;font:16px/1.4 "Segoe UI",sans-serif;background:#faf8f2;color:#314634}main{padding:24px}.pair{display:grid;grid-template-columns:1fr 1fr;gap:16px}img{width:100%;height:auto;border:1px solid rgb(49 70 52 / 14%);background:#fff}figure{margin:0}section{margin:0 0 32px}</style><main><h1>THEME-01 before and after</h1>${cards}</main>`
fs.writeFileSync(path.join(out, 'index.html'), html)
console.log('pairs', names.length)
