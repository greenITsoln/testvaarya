import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import {spawnSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'
const root=fileURLToPath(new URL('../',import.meta.url))
const read=p=>fs.readFileSync(p,'utf8')
const plan=JSON.parse(read('docs/plan.json'))
const ids=Array.from({length:18},(_,i)=>String(i+1).padStart(2,'0'))
test('18 sequential tasks, matching files and ledger',()=>{
 assert.deepEqual(plan.map(x=>x.id),ids)
 for(const p of plan){
  const t=read('docs/phases/'+p.id+'.md')
  assert.ok(t.includes(p.brief)&&t.includes(p.tests))
  assert.ok(t.includes('node scripts/check.mjs '+p.id))
  assert.equal(read('docs/STATUS.md').split('\n').filter(l=>l.startsWith('- '+p.id+' ')).length,1)
  for(const [path] of t.matchAll(/docs\/[a-zA-Z0-9/]+\.md/g)){
   if(path!=='docs/schema.md')assert.ok(read(path).length>20,path)
  }
 }
})
test('27 numbered changes and A–D assigned, 122 screen dispositions',()=>{
 const expected=Array.from({length:27},(_,i)=>String(i+1).padStart(2,'0')).concat(['A','B','C','D'])
 assert.deepEqual([...new Set(plan.flatMap(p=>p.changes))].sort(),expected)
 const map=read('docs/MAP.md')
 assert.doesNotMatch(map,/UNMAPPED/)
 const screens=[...map.matchAll(/^\| ([A-Z]\d\d(?:-E)?) \|/gm)].map(m=>m[1])
 assert.equal(new Set(screens).size,122)
 for(const k of plan.flatMap(p=>p.screens))assert.ok(screens.includes(k),k)
})
test('sample data and budget arithmetic',()=>{
 const rows=read('fixtures/ten.csv').trim().split(/\r?\n/).slice(1).map(s=>s.split(','))
 assert.equal(rows.length,10)
 assert.equal(new Set(rows.map(r=>r[2])).size,10)
 assert.ok(rows.every(r=>r[2].endsWith('@example.com')&&r[4]))
 assert.ok(rows.some(r=>!r[0]))
 const f=JSON.parse(read('fixtures/cases.json'))
 assert.equal(rows.reduce((s,r)=>s+Number(r[7])*100,0),f.subtotal)
 assert.equal(f.budgets.reduce((s,r)=>s+r.count*r.unit,0),f.subtotal)
 assert.equal(read('fixtures/template.csv').trim().split('\n').length,2)
 assert.match(read('fixtures/template.csv'),/EXAMPLE ONLY/)
 assert.match(read('fixtures/invalid.csv'),/PERSON1@example.com/)
})
test('phase selector rejects unknown input and prints only the next instruction',()=>{
 const run=id=>spawnSync(process.execPath,['scripts/phase.mjs',id],{encoding:'utf8'})
 assert.notEqual(run('99').status,0)
 const next=ids.find(k=>!read('docs/STATUS.md').includes('- '+k+' PASS '))
 if(next){
  assert.ok(run('next').stdout.includes('phases/'+next+'.md'))
  if(next!=='18')assert.notEqual(run('18').status,0)
 }
})
test('private reference pack when present',()=>{
 if(!fs.existsSync('private'))return
 const atlas=read('private/index.html')
 const paths=[...atlas.matchAll(/href="(screens\/[^"]+\.png)"/g)].map(m=>m[1])
 assert.equal(new Set(paths).size,122)
 for(const path of paths)assert.ok(fs.statSync('private/'+path).size>1000)
 const old=read('private/legacy.html')
 const scripts=[...old.matchAll(/<script>([\s\S]*?)<\/script>/g)]
 assert.ok(scripts.length)
 for(const m of scripts)new Function(m[1])
})
test('demo rehearsal contract includes both privacy checks and payment simulation',()=>{
 const s=read('tests/demo-contract.ts')
 for(const id of ['demo-banner','simulate-capture','eligible-gifts','demo-reset','42 Fictional Lane','order-status'])assert.ok(s.includes(id))
 assert.ok(read('docs/phases/04.md').includes('partner.spec.ts'))
})
test('local phases keep development, client, and production authorisation distinct',()=>{
 const decisions=read('docs/DECISIONS.md')
 const check=read('scripts/check.mjs')
 assert.match(decisions,/Local development authorisation: APPROVED/)
 assert.match(decisions,/Client design approval: (PENDING|APPROVED)/)
 assert.match(decisions,/Production deployment authorisation: (PENDING|APPROVED)/)
 assert.match(check,/Local development authorisation: APPROVED/)
 assert.doesNotMatch(check,/includes\('Design approval: APPROVED'\)/)
 assert.match(read('docs/phases/05.md'),/Local development authorisation/)
 assert.match(read('docs/phases/18.md'),/Local development authorisation/)
 assert.match(read('AGENTS.md'),/Client design approval/)
 assert.match(read('README.md'),/Production deployment authorisation/)
 assert.ok(fs.existsSync('scripts/run-check.ps1'))
 assert.ok(fs.existsSync('scripts/load-local-env.mjs'))
 assert.match(read('scripts/check.mjs'),/load-local-env\.mjs/)
 assert.match(read('RUN.md'),/node scripts\/check\.mjs 05 --full/)
 const ignore=read('.gitignore')
 assert.match(ignore,/\.env/)
 assert.ok(read('.cursorignore').includes('.env'))
})
test('gate scripts reject bad input and failing tests exit nonzero',()=>{
 const bad=spawnSync(process.execPath,['scripts/check.mjs','99'],{cwd:root,stdio:'pipe',encoding:'utf8'})
 assert.notEqual(bad.status,0)
 assert.match(bad.stderr,/BLOCKED/)
 const fail=spawnSync(process.execPath,['-e','process.exit(3)'],{cwd:root,stdio:'pipe'})
 assert.equal(fail.status,3)
 const vitest=spawnSync(process.platform==='win32'?'cmd.exe':'npm',process.platform==='win32'?['/d','/c','npm','exec','vitest','run','--config','vitest.config.ts','tests/harness-failure.test.ts']:['exec','vitest','run','--config','vitest.config.ts','tests/harness-failure.test.ts'],{cwd:root+'/web',stdio:'pipe'})
 assert.notEqual(vitest.status,0)
})
