#!/usr/bin/env node
/**
 * Restore a local pg_dump into a disposable database, verify migration metadata, then drop it.
 * Never restores into varyaa, varyaa_test, or production names.
 */
import fs from 'node:fs'
import path from 'node:path'
import {spawnSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'

const root = fileURLToPath(new URL('../../', import.meta.url))
const protectedNames = new Set(['varyaa', 'varyaa_test', 'postgres', 'template0', 'template1'])

function fail(msg) {
  console.error('BLOCKED • ' + msg)
  process.exit(1)
}

function docker(args, input) {
  const run = spawnSync('docker', args, {
    encoding: input ? 'buffer' : 'utf8',
    input,
    maxBuffer: 512 * 1024 * 1024,
  })
  if (run.status !== 0) {
    fail(run.stderr?.toString() || run.stdout?.toString() || 'docker command failed')
  }
  return run.stdout
}

const dumpArg = process.argv[2]
if (!dumpArg) fail('usage: node scripts/ops/db-restore-verify.mjs <path-to.dump>')

const dumpPath = path.resolve(dumpArg)
if (!fs.existsSync(dumpPath)) fail('dump file not found: ' + dumpPath)

const container = process.env.VARYAA_PG_CONTAINER || 'varyaa-postgres-1'
const user = process.env.PGUSER || 'varyaa'
const stamp = Date.now()
const targetDb = `varyaa_restore_drill_${stamp}`
if (protectedNames.has(targetDb) || !/^varyaa_restore_drill_[0-9]+$/.test(targetDb)) {
  fail('refusing unexpected restore target ' + targetDb)
}

console.log('Creating disposable database', targetDb)
docker(['exec', container, 'psql', '-U', user, '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', `CREATE DATABASE ${targetDb}`])

const dump = fs.readFileSync(dumpPath)
console.log('Restoring backup into', targetDb)
docker(['exec', '-i', container, 'pg_restore', '-U', user, '-d', targetDb, '--no-owner', '--no-privileges'], dump)

const count = docker([
  'exec',
  container,
  'psql',
  '-U',
  user,
  '-d',
  targetDb,
  '-tAc',
  'SELECT count(*) FROM schema_migrations',
]).trim()
console.log('schema_migrations rows in restore copy:', count)
if (count === '' || Number(count) < 1) {
  fail('restore verification failed — expected applied migrations')
}

docker(['exec', container, 'psql', '-U', user, '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', `DROP DATABASE ${targetDb}`])
console.log('Dropped disposable database', targetDb)
console.log('Restore drill complete — source database was not modified')