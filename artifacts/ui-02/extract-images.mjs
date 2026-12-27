import fs from 'node:fs'
import path from 'node:path'

const raw = fs.readFileSync('private/legacy.html', 'utf8')
const re = /"(festive|wellness|third)"\s*:\s*"(data:image\/(jpeg|png|webp);base64,([A-Za-z0-9+/=]+))"/g
const out = path.resolve('web/src/assets/gifts')
fs.mkdirSync(out, { recursive: true })
let count = 0
for (const match of raw.matchAll(re)) {
  const [, name, , ext, b64] = match
  const file = path.join(out, `${name}.${ext === 'jpeg' ? 'jpg' : ext}`)
  fs.writeFileSync(file, Buffer.from(b64, 'base64'))
  console.log(name, ext, fs.statSync(file).size)
  count += 1
}
console.log('written', count)

const js = fs.readFileSync('artifacts/ui-02/legacy-script-0.js', 'utf8')
const artIdx = js.indexOf('function art(')
console.log('art idx', artIdx)
console.log(js.slice(artIdx, artIdx + 500))

const productsIdx = js.indexOf('const products=')
console.log('\nPRODUCTS\n', js.slice(productsIdx, productsIdx + 2500))
