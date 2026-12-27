import fs from 'node:fs'
import path from 'node:path'
import {spawnSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'
import {applyE2eApiProfile,applyGateProfile,loadLocalEnv,missingEnvMessage} from './load-local-env.mjs'
const repoRoot=fileURLToPath(new URL('../',import.meta.url))
process.chdir(repoRoot)
function requireCheck(ok,message){if(!ok){console.error('BLOCKED • '+message);process.exit(1)}}
function run(dir,exe,...args){
 console.log('>',dir,exe,...args)
 const win=exe==='npm' && process.platform==='win32'
 const r=spawnSync(win?'cmd.exe':exe,win?['/d','/c',exe,...args]:args,{cwd:dir,stdio:'inherit'})
 requireCheck(r.status===0,r.error?.message||exe+' exit '+r.status)
}
const [id,extra,...other]=process.argv.slice(2)
requireCheck(/^(0[0-9]|1[0-8])$/.test(id)&&(!extra||extra==='--full')&&!other.length,'Use 00 through 18 [--full]')
const n=Number(id)
if(n>=5){
 requireCheck(loadLocalEnv(repoRoot,{required:true}),missingEnvMessage(id,extra==='--full'))
 applyGateProfile(n)
}
run('.',process.execPath,'--test','tests/kit.test.mjs')
if(!n){console.log('Kit only. Application not tested.');process.exit(0)}
const ledger=fs.readFileSync('docs/STATUS.md','utf8')
const ids=Array.from({length:n},(_,i)=>String(i+1).padStart(2,'0'))
for(const prev of ids.slice(0,-1))requireCheck(ledger.includes('- '+prev+' PASS '),'Unverified prior phase '+prev)
if(n>=4)requireCheck(fs.existsSync("web/e2e/p04/partner.spec.ts"),"Missing partner rehearsal spec")
if(n>=5){
 const decisions=fs.readFileSync('docs/DECISIONS.md','utf8')
 requireCheck(decisions.includes('Local development authorisation: APPROVED'),'Missing local development authorisation')
 requireCheck(/Client design approval: (PENDING|APPROVED)/.test(decisions),'Missing client design approval record')
 requireCheck(/Production deployment authorisation: (PENDING|APPROVED)/.test(decisions),'Missing production deployment authorisation record')
 const dev=URL.parse(process.env.DATABASE_URL||'')
 const u=URL.parse(process.env.TEST_DATABASE_URL||'')
 const local=value=>value&&['postgres:','postgresql:'].includes(value.protocol)&&['localhost','127.0.0.1','[::1]'].includes(value.hostname)&&!value.search
 const gateHint=missingEnvMessage(id,extra==='--full')
 requireCheck(local(dev)&&/^\/[a-zA-Z0-9_]+$/.test(dev.pathname)&&!dev.pathname.endsWith('_test'),'DATABASE_URL must be a local development database without query parameters. '+gateHint)
 requireCheck(local(u)&&/^\/[a-zA-Z0-9_]+_test$/.test(u.pathname)&&process.env.APP_ENV==='test','TEST_DATABASE_URL must be a local disposable *_test database and APP_ENV must be test for this gate. '+gateHint)
}
const targets=extra||[4,12,18].includes(n)?ids:[id]
for(const f of ['web/package.json','web/package-lock.json','api/go.mod'])requireCheck(fs.existsSync(f),'Missing '+f)
for(const p of targets){
 const dir='web/e2e/p'+p
 requireCheck(fs.existsSync(dir)&&fs.readdirSync(dir).some(f=>f.endsWith('.spec.ts')&&fs.statSync(dir+'/'+f).size>0),'Missing '+dir+'/*.spec.ts')
}
for(const task of ['lint','typecheck','test','build','build:demo'])run('web','npm','run',task)
run('api','go','vet','./...')
run('api','go','test','-count=1','./...')
if(n>=5){
 requireCheck(fs.readdirSync('api',{recursive:true}).some(f=>String(f).endsWith('_test.go')&&/go:build .*integration/.test(fs.readFileSync(path.join('api',String(f)),'utf8'))),'Missing Go integration suite')
 run('.','docker','compose','up','-d','--wait')
 run('api','go','test','-tags=integration','-count=1','./...')
 process.env.VARYAA_E2E_API='1'
 applyE2eApiProfile()
}
run('web','npm','run','e2e','--',...targets.map(p=>'e2e/p'+p+'/'))
console.log('Local gate '+id+' passed. Inspect test counts. No live acceptance implied.')
