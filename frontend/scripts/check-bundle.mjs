// Build-time guard for the GameAP plugin frontend bundle.
//
// The panel concatenates every active plugin bundle into one /plugins.js module,
// so the bundle must be wrapped in a single IIFE with exactly one top-level
// binding: the plugin's uniquely named export. Without the wrap, Rollup's
// minified top-level consts collide with the other plugins and NO plugin loads
// ("SyntaxError: Identifier 'w' has already been declared").
//
// Usage: node scripts/check-bundle.mjs <ExportedName> [dist/plugin.js]
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const exportedName = process.argv[2]
if (!exportedName) {
  console.error('usage: check-bundle.mjs <ExportedName> [dist/plugin.js]')
  process.exit(2)
}
const here = dirname(fileURLToPath(import.meta.url))
const file = process.argv[3] ? resolve(process.argv[3]) : resolve(here, '..', 'dist', 'plugin.js')

const code = readFileSync(file, 'utf8')
const problems = []

if (!code.startsWith(`const ${exportedName} = (function() {\n`)) {
  problems.push(`the bundle must start with "const ${exportedName} = (function() {"`)
}
if (!code.trimEnd().endsWith(`export { ${exportedName} };`)) {
  problems.push(`the bundle must end with "export { ${exportedName} };"`)
}
const header = code.slice(0, code.indexOf('\n'))
if (/window\.Vue/.test(header)) {
  problems.push('the bundle head destructures window.Vue at top level (missing IIFE wrap)')
}
if (/export\s+default\b/.test(code)) {
  problems.push('export default is not allowed (collides when concatenated)')
}
const exportsCount = (code.match(/\nexport\s/g) || []).length
if (exportsCount !== 1) {
  problems.push(`expected exactly 1 export, found ${exportsCount}`)
}
try {
  execFileSync(process.execPath, ['--check', file], { stdio: 'pipe' })
} catch (err) {
  problems.push(`node --check failed: ${String(err.stderr || err).trim().split('\n').slice(0, 3).join(' ')}`)
}

if (problems.length) {
  for (const problem of problems) console.error(`bundle check: ${problem}`)
  process.exit(1)
}
console.log(`bundle check ok: ${exportedName} wrapped in a single IIFE (${code.length} bytes)`)
