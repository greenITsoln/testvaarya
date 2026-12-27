import fs from 'node:fs'
const js = fs.readFileSync('artifacts/ui-02/legacy-script-0.js', 'utf8')
for (const name of ['function why', 'function how', 'function faq', 'function enquiry', 'function legal', 'function helpPublic', 'function productPage']) {
  const i = js.indexOf(name)
  console.log('\n====', name, i, '====\n')
  console.log(js.slice(i, i + 1800))
}
