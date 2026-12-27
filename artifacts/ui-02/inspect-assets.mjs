import fs from 'node:fs'

const js = fs.readFileSync('artifacts/ui-02/legacy-script-0.js', 'utf8')
const start = js.indexOf('const ASSETS')
const start2 = js.indexOf('ASSETS=')
console.log('ASSETS idx', start, start2)
const idx = js.indexOf('ASSETS')
console.log(js.slice(Math.max(0, idx - 80), idx + 200))

const raw = fs.readFileSync('private/legacy.html', 'utf8')
const matches = [...raw.matchAll(/([A-Za-z0-9_]+)\s*:\s*"(data:image\/[^"]{0,40})/g)]
const sizes = new Map()
for (const m of raw.matchAll(/data:image\/(jpeg|png|webp);base64,([A-Za-z0-9+/=]+)/g)) {
  const key = `${m[1]}:${m[2].length}`
  sizes.set(m[1], (sizes.get(m[1]) || 0) + 1)
}
console.log('image counts', Object.fromEntries(sizes))
console.log('prefix matches', matches.slice(0, 20).map((m) => m[0].slice(0, 80)))
