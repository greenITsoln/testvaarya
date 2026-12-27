#!/usr/bin/env node
import {spawnSync} from 'node:child_process'
import path from 'node:path'
import {fileURLToPath} from 'node:url'

const webRoot = fileURLToPath(new URL('..', import.meta.url))
const apiBase = (process.env.VITE_API_BASE_URL ?? '').trim()

function fail(message) {
  console.error('BLOCKED • ' + message)
  process.exit(1)
}

if (!apiBase) {
  fail('set VITE_API_BASE_URL to the public HTTPS API origin before production build')
}

let parsed
try {
  parsed = new URL(apiBase)
} catch {
  fail('VITE_API_BASE_URL is not a valid URL')
}

if (parsed.protocol !== 'https:') {
  fail('production build requires https VITE_API_BASE_URL')
}

const host = parsed.hostname.toLowerCase()
if (host === 'localhost' || host === '127.0.0.1' || host === '::1') {
  fail('production build must not embed loopback API hosts')
}

if (apiBase.includes('CHANGE_ME') || apiBase.includes('example.com')) {
  fail('production build refuses placeholder API origins')
}

const run = spawnSync('npm', ['run', 'build'], {
  cwd: webRoot,
  stdio: 'inherit',
  env: {...process.env, VITE_API_BASE_URL: apiBase.replace(/\/$/, '')},
  shell: process.platform === 'win32',
})
if (run.status !== 0) {
  fail('vite production build failed')
}
console.log('Production web dist written to', path.join(webRoot, 'dist'))