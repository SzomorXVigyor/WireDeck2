import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const localesRoot = path.resolve(__dirname, '..', 'src', 'locales')
const baseLocale = 'en'

function flatten(obj, prefix = '', out = new Map()) {
  for (const [k, v] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v !== null && typeof v === 'object' && !Array.isArray(v)) {
      flatten(v, full, out)
    } else {
      out.set(full, v)
    }
  }
  return out
}

function extractPlaceholders(str) {
  if (typeof str !== 'string') return []
  const matches = new Set()
  const re = /\{([a-zA-Z0-9_]+)\}/g
  let m
  while ((m = re.exec(str)) !== null) {
    matches.add(m[1])
  }
  return [...matches].sort()
}

const entries = fs
  .readdirSync(localesRoot, { withFileTypes: true })
  .filter((d) => d.isDirectory())
  .map((d) => d.name)
  .sort()

if (!entries.includes(baseLocale)) {
  console.error(`Base locale directory "${baseLocale}" not found under ${localesRoot}`)
  process.exit(1)
}

const baseDir = path.join(localesRoot, baseLocale)
const baseFiles = fs
  .readdirSync(baseDir)
  .filter((f) => f.endsWith('.json'))
  .sort()

const baseMaps = new Map()
for (const file of baseFiles) {
  const parsed = JSON.parse(fs.readFileSync(path.join(baseDir, file), 'utf8'))
  baseMaps.set(file, flatten(parsed))
}

let errors = 0

for (const locale of entries) {
  if (locale === baseLocale) continue
  const dir = path.join(localesRoot, locale)
  const files = fs
    .readdirSync(dir)
    .filter((f) => f.endsWith('.json'))
    .sort()

  for (const file of baseFiles) {
    if (!files.includes(file)) {
      console.error(`[${locale}] Missing locale file: ${file}`)
      errors++
      continue
    }
    const targetMap = flatten(JSON.parse(fs.readFileSync(path.join(dir, file), 'utf8')))
    const refMap = baseMaps.get(file)

    for (const [key, refVal] of refMap.entries()) {
      if (!targetMap.has(key)) {
        console.error(`[${locale}/${file}] Missing key: ${key}`)
        errors++
        continue
      }
      const targetVal = targetMap.get(key)
      if (typeof targetVal !== 'string' || targetVal.trim() === '') {
        console.error(`[${locale}/${file}] Empty or non-string value for key: ${key}`)
        errors++
        continue
      }
      const refPh = extractPlaceholders(refVal)
      const targetPh = extractPlaceholders(targetVal)
      if (JSON.stringify(refPh) !== JSON.stringify(targetPh)) {
        console.error(
          `[${locale}/${file}] Placeholder mismatch for "${key}": expected [${refPh.join(', ')}], got [${targetPh.join(', ')}]`,
        )
        errors++
      }
    }

    for (const key of targetMap.keys()) {
      if (!refMap.has(key)) {
        console.error(`[${locale}/${file}] Extra key not in ${baseLocale}: ${key}`)
        errors++
      }
    }
  }

  for (const file of files) {
    if (!baseFiles.includes(file)) {
      console.error(`[${locale}] Extra file not in ${baseLocale}: ${file}`)
      errors++
    }
  }
}

if (errors > 0) {
  console.error(`\ni18n parity check failed with ${errors} error(s).`)
  process.exit(1)
}

let totalKeys = 0
for (const map of baseMaps.values()) totalKeys += map.size
console.log(
  `i18n parity check passed: ${entries.length} locales (${entries.join(', ')}), ${baseFiles.length} namespaces, ${totalKeys} keys each.`,
)
