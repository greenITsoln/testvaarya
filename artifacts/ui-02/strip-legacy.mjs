import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('private/legacy.html')
const raw = fs.readFileSync(root, 'utf8')
const stripped = raw.replace(/data:[^"']+/g, 'DATA')
const outDir = path.resolve('artifacts/ui-02')
fs.mkdirSync(outDir, { recursive: true })
fs.writeFileSync(path.join(outDir, 'legacy-stripped.html'), stripped)
const styles = [...stripped.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)]
styles.forEach((match, index) => {
  fs.writeFileSync(path.join(outDir, `legacy-style-${index}.css`), match[1])
})
console.log(JSON.stringify({
  raw: raw.length,
  stripped: stripped.length,
  styles: styles.map((m) => m[1].length),
}, null, 2))
