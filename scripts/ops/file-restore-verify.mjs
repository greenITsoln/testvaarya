#!/usr/bin/env node
/**
 * Copy a disposable file root, archive it, replace the directory, and restore.
 * Does not read or write the developer FILE_ROOT unless FILE_ROOT is set to it.
 */
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import crypto from 'node:crypto'
import {spawnSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'

const root = fileURLToPath(new URL('../../', import.meta.url))

function fail(msg) {
  console.error('BLOCKED • ' + msg)
  process.exit(1)
}

const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'varyaa-file-drill-'))
const source = path.join(scratch, 'files')
const restored = path.join(scratch, 'restored')
fs.mkdirSync(path.join(source, 'invoices'), {recursive: true})
const payload = Buffer.from('%PDF-1.4 acceptance drill\n')
const rel = path.join('invoices', 'drill.pdf')
fs.writeFileSync(path.join(source, rel), payload)
const before = crypto.createHash('sha256').update(payload).digest('hex')

const archived = spawnSync(process.execPath, ['scripts/ops/files-backup.mjs'], {
  cwd: root,
  env: {...process.env, FILE_ROOT: source},
  encoding: 'utf8',
})
if (archived.status !== 0) fail(archived.stderr || archived.stdout || 'archive failed')
const match = archived.stdout.match(/to (.+)/)
if (!match) fail('archive path missing')
const archiveDir = match[1].trim()

fs.rmSync(source, {recursive: true, force: true})
if (fs.existsSync(source)) fail('source directory survived replacement')

fs.mkdirSync(restored, {recursive: true})
for (const entry of fs.readdirSync(archiveDir)) {
  if (entry === 'MANIFEST.json') continue
  const from = path.join(archiveDir, entry)
  const dest = path.join(restored, entry)
  fs.cpSync(from, dest, {recursive: true})
}
const afterBody = fs.readFileSync(path.join(restored, rel))
const after = crypto.createHash('sha256').update(afterBody).digest('hex')
if (after !== before) fail('restored checksum mismatch')
const manifest = JSON.parse(fs.readFileSync(path.join(archiveDir, 'MANIFEST.json'), 'utf8'))
if (manifest.files.length !== 1 || manifest.files[0].sha256 !== before) fail('manifest mismatch')

fs.rmSync(scratch, {recursive: true, force: true})
fs.rmSync(archiveDir, {recursive: true, force: true})
console.log('File restore drill passed. checksum', before, 'files', manifest.files.length)
console.log('Disposable directories removed. Developer file root was not used.')
