#!/usr/bin/env node
import fs from 'node:fs'
import path from 'node:path'
import {spawnSync} from 'node:child_process'
import {fail, repoRootFrom, scanDirectoryForSecrets, sha256File} from './shared.mjs'

const root = repoRootFrom(import.meta.url)
const releaseDir = path.join(root, 'release')
const stagingDir = path.join(root, 'tmp', 'release-staging')

const SOURCE_ALLOW = [
  'api',
  'web',
  'scripts',
  'config',
  'docker',
  'docs',
  'tests',
  'compose.yaml',
  'compose.smoke.yaml',
  'RUN.md',
  'AGENTS.md',
  '.env.example',
  '.github',
]

const SOURCE_DENY = new Set([
  'node_modules',
  '.git',
  'dist-demo',
  'playwright-report',
  'test-results',
  'var',
  'tmp',
  'release',
  'artifacts',
  '.env',
])

function rimraf(dir) {
  if (fs.existsSync(dir)) fs.rmSync(dir, {recursive: true, force: true})
}

function copyTree(src, dest) {
  const name = path.basename(src)
  if (SOURCE_DENY.has(name)) return
  const stat = fs.statSync(src)
  if (stat.isDirectory()) {
    fs.mkdirSync(dest, {recursive: true})
    for (const child of fs.readdirSync(src)) {
      copyTree(path.join(src, child), path.join(dest, child))
    }
    return
  }
  fs.mkdirSync(path.dirname(dest), {recursive: true})
  fs.copyFileSync(src, dest)
}

function zipFolder(sourceDir, zipPath) {
  rimraf(zipPath)
  const ps = spawnSync(
    'powershell',
    [
      '-NoProfile',
      '-Command',
      `Compress-Archive -Path '${sourceDir.replace(/'/g, "''")}\\*' -DestinationPath '${zipPath.replace(/'/g, "''")}' -Force`,
    ],
    {stdio: 'inherit'},
  )
  if (ps.status !== 0) fail('Compress-Archive failed for ' + zipPath)
}

function writeGuide(name, body) {
  fs.writeFileSync(path.join(releaseDir, name), body.trimEnd() + '\n', 'utf8')
}

function runFallbackWebBuild() {
  const res = spawnSync('npm', ['run', 'build'], {
    cwd: path.join(root, 'web'),
    stdio: 'inherit',
    shell: process.platform === 'win32',
  })
  if (res.status !== 0) fail('fallback web build failed')
}

rimraf(releaseDir)
rimraf(stagingDir)
fs.mkdirSync(releaseDir, {recursive: true})

const sourceStage = path.join(stagingDir, 'source')
fs.mkdirSync(sourceStage, {recursive: true})
for (const item of SOURCE_ALLOW) {
  const from = path.join(root, item)
  if (fs.existsSync(from)) copyTree(from, path.join(sourceStage, item))
}
scanDirectoryForSecrets(sourceStage, 'source-stage')
const sourceZip = path.join(releaseDir, 'Varyaa-Source.zip')
zipFolder(sourceStage, sourceZip)

const backendStage = path.join(stagingDir, 'backend')
fs.mkdirSync(backendStage, {recursive: true})
copyTree(path.join(root, 'api'), path.join(backendStage, 'api'))
scanDirectoryForSecrets(backendStage, 'backend-stage')
const backendZip = path.join(releaseDir, 'Varyaa-Backend-Railway.zip')
zipFolder(backendStage, backendZip)

const apiBase = (process.env.VITE_API_BASE_URL ?? '').trim()
let frontendNote = ''
if (apiBase) {
  const built = spawnSync('node', [path.join(root, 'web', 'scripts', 'build-production.mjs')], {
    cwd: path.join(root, 'web'),
    stdio: 'inherit',
    env: {...process.env},
  })
  if (built.status !== 0) fail('production web build failed')
} else {
  runFallbackWebBuild()
  frontendNote = 'SAMPLE — set VITE_API_BASE_URL and re-run package.mjs for a deployable frontend artifact.'
}

const distDir = path.join(root, 'web', 'dist')
if (!fs.existsSync(path.join(distDir, 'index.html'))) fail('web/dist/index.html missing')
scanDirectoryForSecrets(distDir, 'web-dist')
const frontStage = path.join(stagingDir, 'frontend')
rimraf(frontStage)
fs.mkdirSync(frontStage, {recursive: true})
for (const entry of fs.readdirSync(distDir)) {
  copyTree(path.join(distDir, entry), path.join(frontStage, entry))
}
const frontendZip = path.join(releaseDir, 'Varyaa-Frontend-Cloudflare.zip')
zipFolder(frontStage, frontendZip)

const sums = [sourceZip, backendZip, frontendZip].map((zip) => `${sha256File(zip)}  ${path.basename(zip)}`)
fs.writeFileSync(path.join(releaseDir, 'SHA256SUMS.txt'), sums.join('\n') + '\n', 'utf8')

writeGuide('Varyaa-Deployment-Guide.md', `# Varyaa deployment guide (no Git)\n\n${frontendNote ? '> ' + frontendNote + '\n\n' : ''}See docs/deployment.md in the source bundle. Backend root: api/. Frontend: Cloudflare ZIP root = dist contents.`)
writeGuide('Varyaa-Environment-Variables.md', `# Environment variables\n\nProfiles: config/env/*.env.example\n\nPreflight: go run ./cmd/varyaa preflight`)
writeGuide('Varyaa-Database-Setup.md', `# Database\n\nMigrate: /app/varyaa migrate (DATABASE_URL only). Lock 5820190505.`)
writeGuide('Varyaa-Admin-Setup.md', `# Admin\n\nSet ADMIN_BOOTSTRAP_CONFIRM=yes on staging/production. go run ./cmd/varyaa admin-bootstrap`)
writeGuide('Varyaa-Backup-Restore.md', `# Backup\n\nnode scripts/ops/db-backup.mjs — local Docker only.`)
writeGuide('Varyaa-Pending-Decisions.md', `# Pending\n\nClient design approval PENDING. Production deployment authorisation PENDING. GST/delivery/unused amounts unapproved.`)
writeGuide('Varyaa-Release-Report.md', `# Release report\n\nBuilt: ${new Date().toISOString()}\nFrontend: ${frontendNote || apiBase}\n`)

rimraf(stagingDir)
console.log('Release packages written to', releaseDir)