#!/usr/bin/env node
import fs from "node:fs"
import path from "node:path"
import {spawnSync} from "node:child_process"
import {fail, repoRootFrom, scanDirectoryForSecrets, sha256File} from "./shared.mjs"

const root = repoRootFrom(import.meta.url)
const releaseDir = path.join(root, "release")
const extractRoot = path.join(root, "tmp", "release-verify")

function rimraf(dir) {
  if (fs.existsSync(dir)) fs.rmSync(dir, {recursive: true, force: true})
}

for (const name of ["Varyaa-Source.zip", "Varyaa-Backend-Railway.zip", "Varyaa-Frontend-Cloudflare.zip", "SHA256SUMS.txt"]) {
  if (!fs.existsSync(path.join(releaseDir, name))) fail("missing " + name)
}

const sums = fs.readFileSync(path.join(releaseDir, "SHA256SUMS.txt"), "utf8")
for (const name of ["Varyaa-Source.zip", "Varyaa-Backend-Railway.zip", "Varyaa-Frontend-Cloudflare.zip"]) {
  if (!sums.includes(sha256File(path.join(releaseDir, name)))) fail("checksum missing for " + name)
}

function extractZip(zipName, dest) {
  fs.mkdirSync(dest, {recursive: true})
  const zip = path.join(releaseDir, zipName).replace(/'/g, "''")
  const destEsc = dest.replace(/'/g, "''")
  const ps = spawnSync("powershell", ["-NoProfile", "-Command", `Expand-Archive -Path '${zip}' -DestinationPath '${destEsc}' -Force`], {stdio: "inherit"})
  if (ps.status !== 0) fail("extract failed " + zipName)
}

rimraf(extractRoot)
fs.mkdirSync(extractRoot, {recursive: true})
extractZip("Varyaa-Source.zip", path.join(extractRoot, "source"))
extractZip("Varyaa-Backend-Railway.zip", path.join(extractRoot, "backend"))
extractZip("Varyaa-Frontend-Cloudflare.zip", path.join(extractRoot, "frontend"))

scanDirectoryForSecrets(path.join(extractRoot, "frontend"), "frontend")
if (!fs.existsSync(path.join(extractRoot, "frontend", "index.html"))) fail("frontend index.html missing")
if (!fs.existsSync(path.join(extractRoot, "backend", "api", "Dockerfile"))) fail("backend Dockerfile missing")

const docker = spawnSync("docker", ["build", "-f", "api/Dockerfile", "-t", "varyaa-release-verify", "api"], {
  cwd: path.join(extractRoot, "backend"),
  stdio: "inherit",
})
if (docker.status !== 0) fail("Docker build failed")

console.log("Release verification passed")
