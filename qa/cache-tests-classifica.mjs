// Decide se um resultado da suíte cache-tests aprova o cache. Sai com 0 (aprovado), 1 (reprovado) ou 2 (não deu para
// classificar), para o controle negativo não confundir um classificador quebrado com uma reprovação.
// Uso: node cache-tests-classifica.mjs <cópia da suíte> <resultado.json> <exceções.json>
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'

process.on('uncaughtException', (error) => {
  console.error(error)
  process.exit(2)
})

const [suite, resultFile, exceptionFile] = process.argv.slice(2)
const load = (path) => import(pathToFileURL(resolve(suite, path)))

const { determineTestResult, parseResults, resultTypes } = await load('test-engine/lib/results.mjs')
const suites = (await load('tests/index.mjs')).default
const { results } = parseResults(JSON.parse(readFileSync(resultFile)))
const exceptions = JSON.parse(readFileSync(exceptionFile))

const mustPass = ['freshness-max-age', 'vary-match']
const minimum = 0.8
const groups = {
  frescor: ['cc-freshness', 'expires-freshness'],
  Vary: ['vary', 'vary-parse'],
  validação: ['conditional-etag', 'conditional-lm', 'update304'],
  invalidação: ['invalidation']
}
// Sem resultado também entra: um teste que não rodou não aprova nada.
const inconclusive = ['dependency_fail', 'setup_fail', 'harness_fail', 'retry', 'untested']

const typeNames = new Map(Object.entries(resultTypes).map(([name, type]) => [type, name]))
const outcomes = new Map()
const problems = []

for (const { tests } of suites) {
  for (const { id, name, browser_only: browserOnly } of tests) {
    const outcome = typeNames.get(determineTestResult(suites, id, results))

    if (browserOnly && outcome === 'untested') {
      continue
    }

    outcomes.set(id, outcome)

    if (outcome === 'fail' || (inconclusive.includes(outcome) && !(id in exceptions))) {
      problems.push(`${outcome}: ${id} (${name}): ${JSON.stringify(results[id])}`)
    }
  }
}

for (const id of mustPass) {
  if (outcomes.get(id) !== 'pass') {
    problems.push(`${id} tem de passar e deu ${outcomes.get(id)}`)
  }
}

for (const [id, reason] of Object.entries(exceptions)) {
  if (typeof reason !== 'string' || reason.trim() === '') {
    problems.push(`exceção sem motivo: ${id}`)
  }

  // Uma exceção que já não acontece esconderia a próxima falha.
  if (!inconclusive.includes(outcomes.get(id))) {
    problems.push(`exceção sobrando: ${id} deu ${outcomes.get(id)}`)
  }
}

for (const type of Object.keys(resultTypes)) {
  const ids = [...outcomes].filter(([, outcome]) => outcome === type).map(([id]) => id)

  if (ids.length > 0) {
    const listed = ['pass', 'yes', 'no'].includes(type) ? '' : `: ${ids.join(', ')}`
    console.log(`${type} ${ids.length}${listed}`)
  }
}

for (const [group, files] of Object.entries(groups)) {
  const members = files.map((file) => load(`tests/${file}.mjs`))
  const tests = (await Promise.all(members)).flatMap((module) => module.default.tests).filter(({ kind }) => kind !== 'check')
  const passed = tests.filter(({ id }) => outcomes.get(id) === 'pass').length

  console.log(`grupo ${group}: ${passed} de ${tests.length} obrigatórios e ótimos (${Math.floor((100 * passed) / tests.length)}%)`)

  if (passed < minimum * tests.length) {
    problems.push(`grupo ${group} abaixo de ${100 * minimum}%`)
  }
}

if (problems.length > 0) {
  console.log(`\ncache-tests: REPROVADO\n${problems.join('\n')}`)
  process.exit(1)
}

console.log('cache-tests: OK')
