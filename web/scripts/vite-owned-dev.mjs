/**
 * Test- or capture-owned Vite dev server: isolated deps cache + --bypass-lock.
 * Normal `npm run dev` keeps the default cache and project lock.
 *
 * Usage: node scripts/vite-owned-dev.mjs <e2e|capture> -- [vite CLI args...]
 */
import { spawn } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const webRoot = path.resolve(fileURLToPath(new URL('..', import.meta.url)))
const scope = process.argv[2]
const sep = process.argv.indexOf('--')
const viteArgs = sep >= 0 ? process.argv.slice(sep + 1) : []

if (scope !== 'e2e' && scope !== 'capture') {
  console.error('Usage: node scripts/vite-owned-dev.mjs <e2e|capture> -- [vite args...]')
  process.exit(1)
}

const viteBin = path.join(webRoot, 'node_modules', 'vite', 'bin', 'vite.js')
const child = spawn(
  process.execPath,
  [viteBin, ...viteArgs, '--bypass-lock'],
  {
    cwd: webRoot,
    stdio: 'inherit',
    env: {
      ...process.env,
      VARYAA_VITE_CACHE_SCOPE: scope,
    },
  },
)

child.on('exit', (code, signal) => {
  if (signal) process.exit(1)
  process.exit(code ?? 1)
})