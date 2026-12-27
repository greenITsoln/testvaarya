/**
 * Local web port contract: dev, Playwright E2E, and UI capture stay on separate ports.
 * Override with VARYAA_DEV_PORT, VARYAA_E2E_WEB_PORT, VARYAA_CAPTURE_WEB_PORT.
 */

const DEFAULT_DEV_PORT = 5173
const DEFAULT_E2E_WEB_PORT = 5199
const DEFAULT_CAPTURE_WEB_PORT = 5200
const DEFAULT_DEV_API_PORT = 18080
const DEFAULT_E2E_API_PORT = 18081

function parsePort(value, fallback) {
  if (value === undefined || value === '') return fallback
  const n = Number.parseInt(String(value), 10)
  if (!Number.isFinite(n) || n < 1 || n > 65535) return fallback
  return n
}

export function devPort() {
  return parsePort(process.env.VARYAA_DEV_PORT, DEFAULT_DEV_PORT)
}

export function e2eWebPort() {
  const fromGate = process.env.WEB_ORIGIN_GATE?.match(/:(\d+)\s*$/i)?.[1]
  return parsePort(process.env.VARYAA_E2E_WEB_PORT ?? fromGate, DEFAULT_E2E_WEB_PORT)
}

export function captureWebPort() {
  return parsePort(process.env.VARYAA_CAPTURE_WEB_PORT, DEFAULT_CAPTURE_WEB_PORT)
}

export function webOrigin(port) {
  return `http://127.0.0.1:${port}`
}

export function devWebOrigin() {
  return webOrigin(devPort())
}

export function e2eWebOrigin() {
  return webOrigin(e2eWebPort())
}

export function captureWebOrigin() {
  return webOrigin(captureWebPort())
}

export function devApiPort() {
  const fromEnv = process.env.VARYAA_API_ORIGIN?.match(/:(\d+)\s*$/i)?.[1]
  return parsePort(fromEnv ?? process.env.VARYAA_DEV_API_PORT, DEFAULT_DEV_API_PORT)
}

export function e2eApiPort() {
  const fromEnv = process.env.VARYAA_E2E_API_ORIGIN?.match(/:(\d+)\s*$/i)?.[1]
  return parsePort(fromEnv ?? process.env.VARYAA_E2E_API_PORT, DEFAULT_E2E_API_PORT)
}

export function devApiOrigin() {
  const raw = process.env.VARYAA_API_ORIGIN
  if (raw) return raw.replace(/\/$/, '')
  return webOrigin(devApiPort())
}

/** Playwright-owned API stack; never share the development listen port. */
export function e2eApiOrigin() {
  const raw = process.env.VARYAA_E2E_API_ORIGIN
  if (raw) return raw.replace(/\/$/, '')
  return webOrigin(e2eApiPort())
}