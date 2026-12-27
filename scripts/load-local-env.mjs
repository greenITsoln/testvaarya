import fs from 'node:fs'
import path from 'node:path'

/**
 * Load repository-root .env into process.env without echoing values.
 * Existing shell variables are not overwritten.
 */
export function loadLocalEnv(root, { required = false } = {}) {
  const envPath = path.join(root, '.env')
  if (!fs.existsSync(envPath)) {
    if (required) {
      return false
    }
    return false
  }
  for (const line of fs.readFileSync(envPath, 'utf8').split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) {
      continue
    }
    const eq = trimmed.indexOf('=')
    if (eq < 1) {
      continue
    }
    const key = trimmed.slice(0, eq).trim()
    let value = trimmed.slice(eq + 1).trim()
    if (
      value.length >= 2 &&
      ((value.startsWith('"') && value.endsWith('"')) ||
        (value.startsWith("'") && value.endsWith("'")))
    ) {
      value = value.slice(1, -1)
    }
    if (process.env[key] === undefined) {
      process.env[key] = value
    }
  }
  return true
}

/** Gate-only overrides for phases 05–18 (integration tests and Playwright stack). */
export function applyGateProfile(phaseNumber) {
  if (phaseNumber < 5) {
    return
  }
  process.env.APP_ENV = 'test'
  if (process.env.WEB_ORIGIN_GATE) {
    process.env.WEB_ORIGIN = process.env.WEB_ORIGIN_GATE
  } else if (!process.env.WEB_ORIGIN || process.env.WEB_ORIGIN.includes('localhost:5173')) {
    process.env.WEB_ORIGIN = 'http://127.0.0.1:5199'
  }
  if (!process.env.VARYAA_API_ORIGIN) {
    process.env.VARYAA_API_ORIGIN = 'http://127.0.0.1:18080'
  }
}

/** Playwright stack only — keeps VARYAA_API_ORIGIN on the development port. */
export function applyE2eApiProfile() {
  if (!process.env.VARYAA_E2E_API_ORIGIN) {
    process.env.VARYAA_E2E_API_ORIGIN = 'http://127.0.0.1:18081'
  }
}

export function missingEnvMessage(phase, full) {
  const suffix = full ? ' --full' : ''
  return `Missing .env at the repository root. Run once: Copy-Item .env.example .env — then: node scripts/check.mjs ${phase}${suffix}`
}