#!/usr/bin/env node
/**
 * Dump the local Docker PostgreSQL development database to a timestamped file.
 * Never connects to remote hosts. Does not modify database contents.
 */
import fs from 'node:fs'
import path from 'node:path'
import {spawnSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'

const root = fileURLToPath(new URL('../../', import.meta.url))
const outDir = path.join(root, 'tmp', 'backups', 'postgres')

function fail(msg) {
  console.error('BLOCKED • ' + msg)
  process.exit(1)
}

function parseDb(url) {
  let parsed
  try {
    parsed = new URL(url)
  } catch {
    fail('DATABASE_URL is not a valid URL')
  }
  if (!['postgres:', 'postgresql:'].includes(parsed.protocol)) fail('DATABASE_URL must be postgres')
  const host = parsed.hostname
  if (!['localhost', '127.0.0.1', '[::1]'].includes(host)) {
    fail('db-backup only supports local Docker PostgreSQL')
  }
  const db = decodeURIComponent(parsed.pathname.replace(/^\//, ''))
  if (!db || !/^[a-zA-Z0-9_]+$/.test(db)) fail('database name is invalid')
  const port = parsed.port || '5432'
  return {host, port, db, user: decodeURIComponent(parsed.username || 'varyaa')}
}

const databaseUrl = process.env.DATABASE_URL
if (!databaseUrl) fail('set DATABASE_URL (local only)')

const {db, user} = parseDb(databaseUrl)
const container = process.env.VARYAA_PG_CONTAINER || 'varyaa-postgres-1'

fs.mkdirSync(outDir, {recursive: true})
const stamp = new Date().toISOString().replace(/[:.]/g, '-')
const outfile = path.join(outDir, `${db}_${stamp}.dump`)

const run = spawnSync(
  'docker',
  ['exec', container, 'pg_dump', '-U', user, '-Fc', db],
  {encoding: 'buffer', maxBuffer: 512 * 1024 * 1024},
)
if (run.status !== 0) {
  fail(run.stderr?.toString() || 'pg_dump failed — is postgres running via docker compose?')
}
fs.writeFileSync(outfile, run.stdout)
console.log('Wrote backup', outfile, '(' + run.stdout.length + ' bytes)')