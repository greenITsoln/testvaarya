import crypto from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import {spawnSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'

export const SECRET_PATTERNS = [
  /rzp_(?:live|test)_[A-Za-z0-9]{8,}/i,
  /AKIA[0-9A-Z]{16}/,
  /-----BEGIN (?:RSA |EC )?PRIVATE KEY-----/,
]

export function fail(message) {
  console.error('BLOCKED • ' + message)
  process.exit(1)
}

export function repoRootFrom(metaUrl) {
  return path.resolve(path.dirname(fileURLToPath(metaUrl)), '../..')
}

export function sha256File(filePath) {
  const hash = crypto.createHash('sha256')
  hash.update(fs.readFileSync(filePath))
  return hash.digest('hex')
}

export function scanTextForSecrets(text, label) {
  for (const pattern of SECRET_PATTERNS) {
    if (pattern.test(text)) {
      fail(`${label} contains sensitive pattern (${pattern})`)
    }
  }
}

export function scanDirectoryForSecrets(dir, label = dir) {
  if (!fs.existsSync(dir)) return
  for (const entry of fs.readdirSync(dir, {withFileTypes: true})) {
    const full = path.join(dir, entry.name)
    const childLabel = path.join(label, entry.name)
    if (entry.isDirectory()) {
      scanDirectoryForSecrets(full, childLabel)
      continue
    }
    if (/\.example$/i.test(entry.name) || entry.name === '.env.example') {
      continue
    }
    if (/_test\.(go|ts)$/i.test(entry.name) || /\.spec\.ts$/i.test(entry.name)) {
      continue
    }
    if (childLabel.includes(`${path.sep}docs${path.sep}`)) {
      continue
    }
    if (!/\.(js|mjs|ts|tsx|json|html|css|sql|go|yaml|yml|toml|txt)$/i.test(entry.name)) {
      continue
    }
    scanTextForSecrets(fs.readFileSync(full, 'utf8'), childLabel)
  }
}

export function run(cmd, args, options = {}) {
  const win = cmd === 'npm' && process.platform === 'win32'
  const res = spawnSync(win ? 'cmd.exe' : cmd, win ? ['/d', '/c', cmd, ...args] : args, {
    stdio: 'inherit',
    ...options,
  })
  if (res.status !== 0) {
    fail(`${cmd} ${args.join(' ')} failed`)
  }
}