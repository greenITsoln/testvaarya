import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const publicDir = path.join(webRoot, 'public')
const distDir = path.join(webRoot, 'dist')
const classic = path.join(publicDir, 'varyaa-classic.html')
const indexOut = path.join(distDir, 'index.html')

if (!fs.existsSync(classic)) {
  console.error('Missing web/public/varyaa-classic.html')
  process.exit(1)
}

fs.rmSync(distDir, { recursive: true, force: true })
fs.mkdirSync(distDir, { recursive: true })

fs.copyFileSync(classic, indexOut)

for (const name of fs.readdirSync(publicDir)) {
  if (name === 'varyaa-classic.html' || name === '_redirects') {
    continue
  }
  const src = path.join(publicDir, name)
  const dest = path.join(distDir, name)
  const stat = fs.statSync(src)
  if (stat.isDirectory()) {
    fs.cpSync(src, dest, { recursive: true })
  } else {
    fs.copyFileSync(src, dest)
  }
}

console.log(`Classic frontend built → web/dist/index.html (${fs.statSync(indexOut).size} bytes)`)