import fs from 'node:fs'

const html = fs.readFileSync('artifacts/ui-02/legacy-stripped.html', 'utf8')
const body = html.replace(/<style[\s\S]*?<\/style>/g, '')
const text = body
  .replace(/<script[\s\S]*?<\/script>/g, '')
  .replace(/<[^>]+>/g, (tag) => {
    const name = tag.match(/^<\/?([a-z0-9]+)/i)?.[1] ?? ''
    const cls = tag.match(/class="([^"]*)"/)?.[1]
    const id = tag.match(/id="([^"]*)"/)?.[1]
    if (tag.startsWith('</')) return `\n</${name}>\n`
    const bits = [name]
    if (id) bits.push(`#${id}`)
    if (cls) bits.push(`.${cls.replace(/\s+/g, '.')}`)
    return `\n<${bits.join(' ')}>`
  })
  .replace(/[ \t]+\n/g, '\n')
  .replace(/\n{3,}/g, '\n\n')
fs.writeFileSync('artifacts/ui-02/legacy-outline.txt', text)
console.log('outline', text.length)
