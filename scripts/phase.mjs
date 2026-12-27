import fs from 'node:fs'
import {fileURLToPath} from 'node:url'
process.chdir(fileURLToPath(new URL('../',import.meta.url)))
const ledger=fs.readFileSync('docs/STATUS.md','utf8')
const plan=JSON.parse(fs.readFileSync('docs/plan.json','utf8'))
const pass=id=>ledger.includes('- '+id+' PASS ')
const next=plan.find(p=>!pass(p.id))
const id=process.argv[2]==='next'?next?.id:process.argv[2]
const x=plan.find(p=>p.id===id)
if(!x){console.error(next?'Use 01–18 or next':'Review the release checklist');process.exit(1)}
if(next && Number(id)>Number(next.id)){console.error('Complete '+next.id+' first');process.exit(1)}
console.log('Implement only @docs/phases/'+id+'.md following @AGENTS.md. Run node scripts/check.mjs '+id+', update @docs/STATUS.md with actual evidence and stop. No deployment.')
