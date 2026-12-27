import { spawn } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { captureWebPort } from './dev-ports.mjs'

const webRoot = path.resolve(fileURLToPath(new URL('..', import.meta.url)))
const port = captureWebPort()
const launcher = path.join(webRoot, 'scripts', 'vite-owned-dev.mjs')

const child = spawn(
  process.execPath,
  [launcher, 'capture', '--', '--host', '127.0.0.1', '--strictPort', '--port', String(port)],
  { cwd: webRoot, stdio: 'inherit', env: process.env },
)

child.on('exit', (code, signal) => {
  if (signal) process.exit(1)
  process.exit(code ?? 1)
})