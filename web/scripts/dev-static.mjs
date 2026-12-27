import { spawn, spawnSync } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { loadLocalEnv } from '../../scripts/load-local-env.mjs'

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const repoRoot = path.resolve(webRoot, '..')

const built = spawnSync(process.execPath, ['scripts/build-vercel.mjs'], {
  cwd: webRoot,
  stdio: 'inherit',
})
if (built.status !== 0) {
  process.exit(built.status ?? 1)
}

loadLocalEnv(repoRoot)

const api =
  process.env.VARYAA_API_ORIGIN ||
  process.env.VITE_API_BASE_URL ||
  'http://127.0.0.1:18080'

const port = process.env.VARYAA_WEB_PORT || '5173'

const vite = path.join(webRoot, 'node_modules', 'vite', 'bin', 'vite.js')
const child = spawn(
  process.execPath,
  [
    vite,
    'preview',
    '--config',
    path.join(webRoot, 'vite.static.config.ts'),
    '--host',
    '127.0.0.1',
    '--port',
    port,
    '--strictPort',
  ],
  {
    cwd: webRoot,
    stdio: 'inherit',
    env: { ...process.env, VARYAA_API_PROXY_TARGET: api },
  },
)

child.on('exit', (code) => process.exit(code ?? 0))