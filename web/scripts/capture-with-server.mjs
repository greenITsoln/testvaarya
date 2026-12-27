/**
 * Starts a capture-scoped Vite server, runs a capture script, then stops the server.
 */
import { spawn } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { captureWebOrigin, captureWebPort } from './dev-ports.mjs'

const webRoot = path.resolve(fileURLToPath(new URL('..', import.meta.url)))
const captureScript = process.argv[2]

if (!captureScript) {
  console.error('Usage: node scripts/capture-with-server.mjs <capture-script.mjs> [baseURL]')
  process.exit(1)
}

const port = captureWebPort()
const origin = (process.argv[3] || captureWebOrigin()).replace(/\/$/, '')

function waitForServerReady(child, timeoutMs = 120_000) {
  return new Promise((resolve, reject) => {
    let settled = false
    const deadline = Date.now() + timeoutMs

    const finish = (err) => {
      if (settled) return
      settled = true
      clearInterval(poll)
      if (err) reject(err)
      else resolve(undefined)
    }

    const onData = (chunk) => {
      const text = chunk.toString()
      process.stderr.write(chunk)
      if (/Local:\s+http:\/\/127\.0\.0\.1:\d+\//.test(text) || /ready in \d+/i.test(text)) {
        finish()
      }
      if (/Port \d+ is already in use/i.test(text)) {
        finish(new Error(`Capture port ${port} is already in use. Stop the other Vite server first.`))
      }
    }

    child.stderr?.on('data', onData)
    child.stdout?.on('data', onData)

    child.once('error', (reason) => finish(reason))
    child.once('exit', (code) => {
      if (!settled) finish(new Error(`Capture Vite exited before ready (code ${code ?? 'unknown'})`))
    })

    const poll = setInterval(() => {
      if (Date.now() > deadline) {
        finish(new Error(`Timed out waiting for capture Vite on port ${port}`))
      }
    }, 500)
  })
}

function runCapture() {
  return new Promise((resolve, reject) => {
    const cap = spawn(process.execPath, [path.join(webRoot, captureScript), origin], {
      cwd: webRoot,
      stdio: 'inherit',
      env: { ...process.env, VITE_E2E_DEMO: 'true' },
    })
    cap.on('error', reject)
    cap.on('exit', (code) => resolve(code ?? 1))
  })
}

const server = spawn(
  process.execPath,
  [
    path.join(webRoot, 'scripts', 'vite-owned-dev.mjs'),
    'capture',
    '--',
    '--mode',
    'demo',
    '--host',
    '127.0.0.1',
    '--strictPort',
    '--port',
    String(port),
  ],
  {
    cwd: webRoot,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: {
      ...process.env,
      VITE_E2E_DEMO: 'true',
    },
  },
)

let shuttingDown = false

function stopServer() {
  if (shuttingDown || server.killed) return
  shuttingDown = true
  server.kill('SIGTERM')
}

process.on('SIGINT', () => {
  stopServer()
  process.exit(130)
})
process.on('SIGTERM', () => {
  stopServer()
  process.exit(143)
})

let exitCode = 0
try {
  await waitForServerReady(server)
  exitCode = await runCapture()
} catch (reason) {
  console.error(reason)
  exitCode = 1
} finally {
  stopServer()
  await new Promise((resolve) => {
    if (server.exitCode != null) {
      resolve(undefined)
      return
    }
    server.once('exit', () => resolve(undefined))
    setTimeout(() => {
      if (!server.killed) server.kill('SIGKILL')
      resolve(undefined)
    }, 10_000)
  })
}

process.exit(exitCode)