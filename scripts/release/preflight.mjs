#!/usr/bin/env node
import fs from "node:fs"
import path from "node:path"
import {spawnSync} from "node:child_process"
import {fail, repoRootFrom} from "./shared.mjs"

const root = repoRootFrom(import.meta.url)
const envFile = process.argv[2] ? path.resolve(process.argv[2]) : path.join(root, ".env")
if (!fs.existsSync(envFile)) fail("environment file not found: " + envFile)

for (const line of fs.readFileSync(envFile, "utf8").split(/\r?\n/)) {
  const trimmed = line.trim()
  if (!trimmed || trimmed.startsWith("#")) continue
  const idx = trimmed.indexOf("=")
  if (idx === -1) continue
  process.env[trimmed.slice(0, idx)] = trimmed.slice(idx + 1)
}

const res = spawnSync("go", ["run", "./cmd/varyaa", "preflight"], {
  cwd: path.join(root, "api"),
  stdio: "inherit",
  env: {...process.env},
})
if (res.status !== 0) fail("API preflight failed")
console.log("Preflight ok for", process.env.APP_ENV ?? "unknown")
