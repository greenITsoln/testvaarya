#!/usr/bin/env node
/**
 * Archive FILE_ROOT into tmp/backups/files without deleting the source tree.
 */
import fs from 'node:fs'
import path from 'node:path'
import crypto from 'node:crypto'
import {fileURLToPath} from 'node:url'

const root = fileURLToPath(new URL('../../', import.meta.url))

function fail(msg) {
  console.error('BLOCKED • ' + msg)
  process.exit(1)
}

const fileRoot = process.env.FILE_ROOT || path.join(root, 'var', 'files')
const abs = path.resolve(fileRoot)
if (!fs.existsSync(abs)) {
  fs.mkdirSync(abs, {recursive: true, mode: 0o700})
}

const outDir = path.join(root, 'tmp', 'backups', 'files')
fs.mkdirSync(outDir, {recursive: true})
const stamp = new Date().toISOString().replace(/[:.]/g, '-')
const manifest = []
const files = []

function walk(dir, prefix = '') {
  for (const name of fs.readdirSync(dir)) {
    const full = path.join(dir, name)
    const rel = prefix ? prefix + '/' + name : name
    const st = fs.statSync(full)
    if (st.isDirectory()) walk(full, rel)
    else if (st.isFile()) {
      const body = fs.readFileSync(full)
      const hash = crypto.createHash('sha256').update(body).digest('hex')
      manifest.push({path: rel, bytes: body.length, sha256: hash})
      files.push({rel, body})
    }
  }
}

walk(abs)
const archiveDir = path.join(outDir, 'file-root_' + stamp)
fs.mkdirSync(archiveDir, {recursive: true})
for (const {rel, body} of files) {
  const dest = path.join(archiveDir, rel)
  fs.mkdirSync(path.dirname(dest), {recursive: true})
  fs.writeFileSync(dest, body)
}
fs.writeFileSync(path.join(archiveDir, 'MANIFEST.json'), JSON.stringify({root: abs, capturedAt: stamp, files: manifest}, null, 2))
console.log('Archived', files.length, 'files from', abs, 'to', archiveDir)