import fs from 'node:fs'

const html = fs.readFileSync('artifacts/ui-02/legacy-stripped.html', 'utf8')
const scripts = [...html.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)]
scripts.forEach((match, index) => {
  fs.writeFileSync(`artifacts/ui-02/legacy-script-${index}.js`, match[1])
  console.log(index, match[1].length)
})
const css = fs.readFileSync('artifacts/ui-02/legacy-style-0.css', 'utf8')
const cssStart = css.indexOf(':root')
const cssUseful = cssStart >= 0 ? css.slice(cssStart) : css.slice(-80000)
fs.writeFileSync('artifacts/ui-02/legacy-css.css', cssUseful)
console.log('css useful', cssUseful.length, 'start', cssStart)
