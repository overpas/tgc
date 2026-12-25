export const meta = {
  name: 'build',
  description: 'Implement, verify and review a plan of the feature factory or of a task skill without human input, and demo it when its kind asks for this',
  whenToUse: 'Started by /feature-factory, /implement, /fix, /refactor, /perf or /test after the plan. Run again with the same args to continue a stopped build.',
  phases: [
    { title: 'Implementation', detail: 'coder (sonnet, medium) implements the plan or fixes the last failure' },
    { title: 'Verification', detail: 'verifier runs the mandatory gates; a failure goes back to Implementation' },
    { title: 'Code review', detail: 'code-reviewer and architecture-reviewer (opus, high), or only the code-reviewer for perf and test; a high or medium finding or too many low ones go back to Implementation' },
    { title: 'Demo', detail: 'demo records the devices and writes the local HTML presentation, or the change showcase of a task without a spec; a defect goes back to Implementation; not for perf and test' },
    { title: 'Impact analysis', detail: 'impact-analyst (opus, medium) judges what the change could break and writes the impact report; its failure does not fail the build; not for perf and test' },
  ],
}

const ID = /^[a-z0-9][a-z0-9-]*$/
const UI_MODES = ['added', 'changed', 'none']
const FULL = { reviewers: ['code-reviewer', 'architecture-reviewer'], showcase: true }
const LIGHT = { reviewers: ['code-reviewer'], showcase: false }
const KINDS = {
  feature: { ...FULL, title: 'Feature', type: 'feat' },
  change: { ...FULL, title: 'Change', type: 'feat' },
  fix: { ...FULL, title: 'Fix', type: 'fix' },
  refactor: { ...FULL, title: 'Refactoring', type: 'refactor' },
  perf: { ...LIGHT, title: 'Performance change', type: 'perf' },
  test: { ...LIGHT, title: 'Test change', type: 'test' },
}
const DEFAULT_LIMITS = { attempts: 5, stall: 3, demos: 3, lowsPerKloc: 0.5 }
const REVIEWERS = [
  { agentType: 'code-reviewer', prefix: 'C', label: 'review', standpoints: ['intent', 'conventions', 'bugs', 'cheating', 'redundancy', 'nitpicks', 'other'] },
  { agentType: 'architecture-reviewer', prefix: 'A', label: 'architecture review', standpoints: ['placement', 'naming', 'clarity', 'unused', 'other'] },
]

const IMPLEMENTATION = {
  type: 'object',
  required: ['summary', 'commits', 'blockers'],
  properties: {
    summary: { type: 'string' },
    commits: { type: 'array', items: { type: 'string' } },
    blockers: { type: 'array', items: { type: 'string' } },
    disputes: {
      type: 'array',
      items: {
        type: 'object',
        required: ['id', 'reason'],
        properties: { id: { type: 'string' }, reason: { type: 'string' } },
      },
    },
  },
}

const VERIFICATION = {
  type: 'object',
  required: ['status'],
  properties: {
    status: { type: 'string', enum: ['done', 'error'] },
    run: { type: 'string' },
    base: { type: 'string' },
    head: { type: 'string' },
    addedLines: { type: 'integer' },
    message: { type: 'string' },
    gates: {
      type: 'array',
      items: {
        type: 'object',
        required: ['id', 'status', 'exitCode'],
        properties: {
          id: { type: 'string' },
          status: { type: 'string' },
          exitCode: { type: ['integer', 'null'] },
          durationSec: { type: ['number', 'null'] },
          log: { type: ['string', 'null'] },
          fingerprint: { type: 'string' },
          excerpt: { type: 'string' },
        },
      },
    },
  },
}

function reviewSchema(standpoints) {
  return {
    type: 'object',
    required: ['findings', 'notes'],
    properties: {
      findings: {
        type: 'array',
        items: {
          type: 'object',
          required: ['standpoint', 'severity', 'problem', 'change'],
          properties: {
            earlier: { type: 'string' },
            standpoint: { type: 'string', enum: standpoints },
            severity: { type: 'string', enum: ['high', 'medium', 'low'] },
            file: { type: 'string' },
            line: { type: 'integer' },
            problem: { type: 'string' },
            change: { type: 'string' },
          },
        },
      },
      notes: { type: 'array', items: { type: 'string' } },
    },
  }
}

const DEMO = {
  type: 'object',
  required: ['path', 'media', 'highlights', 'defects', 'problems'],
  properties: {
    path: { type: ['string', 'null'] },
    media: { type: 'array', items: { type: 'string' } },
    highlights: { type: 'array', items: { type: 'string' } },
    defects: {
      type: 'array',
      items: {
        type: 'object',
        required: ['evidence', 'problem', 'change'],
        properties: {
          evidence: { type: 'string' },
          file: { type: 'string' },
          line: { type: 'integer' },
          problem: { type: 'string' },
          change: { type: 'string' },
        },
      },
    },
    problems: { type: 'array', items: { type: 'string' } },
  },
}

const LEVEL = { type: ['string', 'null'] }
const IMPACT = {
  type: 'object',
  required: ['path', 'overall', 'blast', 'impact', 'dependencies', 'anomalies', 'problems'],
  properties: {
    path: { type: ['string', 'null'] },
    overall: LEVEL,
    blast: LEVEL,
    impact: LEVEL,
    dependencies: LEVEL,
    anomalies: { type: 'integer' },
    problems: { type: 'array', items: { type: 'string' } },
  },
}
const NO_IMPACT = { path: null, overall: null, blast: null, impact: null, dependencies: null, anomalies: 0, problems: ['the impact analyst returned no result'] }

const input = args ?? {}
const problems = []
const kind = input.kind ?? 'feature'
if (!Object.keys(KINDS).includes(kind)) problems.push(`kind must be one of ${Object.keys(KINDS).join(', ')}`)
const specified = kind === 'feature'
for (const key of ['slug', 'branch', 'baseSha', 'plan', ...(specified ? ['featureDir'] : [])]) {
  if (typeof input[key] !== 'string' || !input[key].trim()) problems.push(`${key} is missing`)
}
if (typeof input.slug === 'string' && !/^[a-z0-9][a-z0-9-]*$/.test(input.slug)) problems.push('slug must be lowercase words joined by hyphens')
if (typeof input.baseSha === 'string' && !/^[0-9a-f]{7,40}$/.test(input.baseSha)) problems.push('baseSha must be a commit hash')
const requested = Array.isArray(input.gates) ? input.gates : []
const invalidGates = requested.filter(id => typeof id !== 'string' || !ID.test(id))
if (invalidGates.length) problems.push(`gate ids must be lowercase words joined by hyphens: ${invalidGates.join(', ')}`)
const gates = [...new Set(requested.filter(id => typeof id === 'string' && ID.test(id)))].sort((a, b) => (b === 'integrity') - (a === 'integrity'))
if (!gates.includes('integrity')) problems.push('gates must include integrity')
if (!UI_MODES.includes(input.ui)) problems.push(`ui must be one of ${UI_MODES.join(', ')}`)
const platforms = Array.isArray(input.demo?.platforms) ? input.demo.platforms : []
const invalidPlatforms = platforms.filter(platform => typeof platform !== 'string' || !ID.test(platform))
if (invalidPlatforms.length) problems.push(`demo platform ids must be lowercase words joined by hyphens: ${invalidPlatforms.join(', ')}`)
const allow = Array.isArray(input.allowProtected) ? input.allowProtected : []
const unsafeAllow = allow.filter(pattern => typeof pattern !== 'string' || !/^[A-Za-z0-9._*\/-]+$/.test(pattern))
if (unsafeAllow.length) problems.push(`allowProtected entries may hold only letters, digits and . _ * / -: ${unsafeAllow.join(', ')}`)
if (input.feedback !== undefined && (typeof input.feedback !== 'string' || !input.feedback.trim())) problems.push('feedback must be a text when present')
const limits = { ...DEFAULT_LIMITS, ...(input.limits ?? {}) }
for (const key of ['attempts', 'stall', 'demos']) {
  if (!Number.isInteger(limits[key]) || limits[key] < 1) problems.push(`limits.${key} must be a positive integer`)
}
if (!Number.isFinite(limits.lowsPerKloc) || limits.lowsPerKloc < 0) problems.push('limits.lowsPerKloc must be a number from 0')
if (problems.length) return { status: 'error', problems }

const artifacts = input.artifacts ?? {}
const { title, type, showcase } = KINDS[kind]
const reviewers = REVIEWERS.filter(reviewer => KINDS[kind].reviewers.includes(reviewer.agentType))
const references = !specified ? [] : [
  `Business spec: ${artifacts.businessSpec ?? `${input.featureDir}/business-spec.md`}`,
  `Technical design: ${artifacts.techDesign ?? 'none'}`,
  `Decision records: ${(artifacts.decisions ?? []).join(', ') || 'none'}`,
  `Design artifacts: ${(artifacts.design ?? []).join(', ') || 'none'}`,
]
const context = [
  `${title}: ${input.slug}, branch ${input.branch}. Base commit: ${input.baseSha}. Commit type: ${type}.`,
  ...references,
  `Mandatory gates: ${gates.join(', ')}`,
  '',
  '## Plan',
  '',
  input.plan,
].join('\n')

const history = []
const ledger = []
let open = []
let notes = []
let demo = null

function stop(reason, detail) {
  log(`stopped: ${reason}`)
  return { status: 'failed', reason, detail, slug: input.slug, branch: input.branch, history, findings: open, notes, demo }
}

function startCommand(run) {
  const allowFlags = allow.map(pattern => ` --allow '${pattern}'`).join('')
  return `git show ${input.baseSha}:scripts/feature-factory/gates.py | python3 - start --base ${input.baseSha} --slug ${input.slug} --run ${run}${allowFlags} ${gates.join(' ')}`
}

function evaluate(verification, run) {
  if (!verification) return { kind: 'environment', message: `the verifier of ${run} returned no result` }
  if (verification.status !== 'done') return { kind: 'environment', message: verification.message ?? 'the gate runner reported an error' }
  if (verification.run !== run || !String(verification.base ?? '').startsWith(input.baseSha)) {
    return { kind: 'environment', message: `the verifier returned a result for another run: ${verification.run} on ${verification.base}` }
  }
  if (!Number.isInteger(verification.addedLines)) return { kind: 'environment', message: `the verifier of ${run} returned no number of added code lines` }
  const byId = Object.fromEntries((verification.gates ?? []).map(gate => [gate.id, gate]))
  const environment = gates.filter(id => byId[id]?.status === 'env-error')
  if (environment.length) return { kind: 'environment', message: environment.map(id => `${id}: ${byId[id].excerpt}`).join('\n') }
  const failing = gates.filter(id => byId[id]?.status !== 'pass' || byId[id]?.exitCode !== 0)
  return { kind: failing.length ? 'fail' : 'pass', failing, byId }
}

function gateFeedback(verdict) {
  return verdict.failing.map(id => {
    const gate = verdict.byId[id]
    if (!gate) return `### Gate ${id}: no result\nThe gate runner reported nothing for this gate.`
    const code = gate.exitCode === null || gate.exitCode === undefined ? '' : ` (exit code ${gate.exitCode})`
    return `### Gate ${id}: ${gate.status}${code}\nFull log: ${gate.log ?? 'none'}\n${gate.excerpt ?? ''}`
  }).join('\n\n')
}

function defectsText(defects) {
  return findingsText(defects.map(defect => ({ ...defect, standpoint: 'demo', problem: `${defect.problem} Evidence: ${defect.evidence}` })))
}

function defectFeedback(text) {
  return `The finished feature has defects that the gates and the review missed. Fix them, and add or correct a test that fails on each one where the test conventions permit it:\n\n${text}`
}

function findingsText(findings) {
  return findings.map((finding, index) => {
    const place = finding.file ? `${finding.file}${finding.line ? `:${finding.line}` : ''}: ` : ''
    const head = finding.id ? `${finding.id} [${finding.severity}, ${finding.standpoint}]` : `${index + 1}. [${finding.standpoint}]`
    return `${head} ${place}${finding.problem}\n   Required change: ${finding.change}`
  }).join('\n')
}

function ledgerText() {
  return ledger.map(entry => {
    const state = entry.lastRound === round - 1 ? 'open in the last review' : 'not reported in the last review'
    const dispute = entry.dispute ? `\n   Dispute of the coder: ${entry.dispute}` : ''
    return `${findingsText([entry])}\n   State: ${state}${dispute}`
  }).join('\n')
}

function record(reviewer, findings) {
  findings.forEach((finding, index) => {
    const known = ledger.find(entry => entry.id === finding.earlier && entry.reviewer === reviewer.agentType)
    const entry = known ?? { id: `${reviewer.prefix}${round}.${index + 1}`, reviewer: reviewer.agentType, reviews: 0, lastRound: 0 }
    if (!known) ledger.push(entry)
    if (entry.lastRound !== round) entry.reviews += 1
    const { standpoint, severity, file, line, problem, change } = finding
    Object.assign(entry, { standpoint, severity, file, line, problem, change, lastRound: round, dispute: null })
  })
}

function gateSummary(verification) {
  return [`head ${verification.head}`, ...(verification.gates ?? []).map(gate => `- ${gate.id}: ${gate.status}`)].join('\n')
}

let defects = input.feedback ?? null
let feedback = defects && defectFeedback(defects)
let lastVerification = null
let lastKey = null
let repeats = 0
let round = 0

async function buildUntilReviewed() {
  for (;;) {
    round += 1
    let verified = false
    for (let attempt = 1; attempt <= limits.attempts && !verified; attempt++) {
      const run = `r${round}a${attempt}`
      const task = feedback ? `## Feedback to fix\n\n${feedback}` : 'Implement the plan.'
      const work = await agent(`${context}\n\n${task}`, { agentType: 'coder', phase: 'Implementation', label: `implement ${run}`, schema: IMPLEMENTATION })
      if (!work) return stop('agent-died', `the coder of ${run} returned no result`)
      history.push({ step: 'implementation', run, summary: work.summary, commits: work.commits })
      for (const dispute of work.disputes ?? []) {
        const entry = ledger.find(candidate => candidate.id === dispute.id)
        if (entry) entry.dispute = dispute.reason
      }
      if (work.blockers.length) return stop('blocked', work.blockers)

      const verification = await agent(`Start command:\n${startCommand(run)}`, { agentType: 'verifier', phase: 'Verification', label: `gates ${run}`, schema: VERIFICATION })
      const verdict = evaluate(verification, run)
      history.push({ step: 'verification', run, verdict: verdict.kind, failing: verdict.failing ?? [] })
      if (verdict.kind === 'environment') return stop('environment', verdict.message)
      lastVerification = verification
      if (verdict.kind === 'pass') {
        verified = true
        lastKey = null
        log(`${run}: all mandatory gates passed`)
        break
      }
      log(`${run}: failing gates ${verdict.failing.join(', ')}`)
      const key = verdict.failing.map(id => `${id}:${verdict.byId[id]?.fingerprint || verdict.byId[id]?.status || 'missing'}`).join('|')
      repeats = key === lastKey ? repeats + 1 : 1
      lastKey = key
      if (repeats >= limits.stall) return stop('stalled', `the same gate failure repeated ${repeats} times:\n${gateFeedback(verdict)}`)
      feedback = gateFeedback(verdict)
    }
    if (!verified) return stop('verification-exhausted', `the gates still fail after ${limits.attempts} attempts in round ${round}:\n${feedback}`)

    const sections = [
      `## Gate results of the last verification\n\n${gateSummary(lastVerification)}`,
      defects && `## Defects to check\n\n${defects}`,
      ledger.length && `## Earlier findings\n\n${ledgerText()}`,
      `Review git diff ${input.baseSha}..HEAD.`,
    ].filter(Boolean)
    const reviewTask = `${context}\n\n${sections.join('\n\n')}`
    const reviews = await parallel(reviewers.map(reviewer => () =>
      agent(reviewTask, { agentType: reviewer.agentType, phase: 'Code review', label: `${reviewer.label} r${round}`, schema: reviewSchema(reviewer.standpoints) })))
    const dead = reviewers.filter((reviewer, index) => !reviews[index])
    if (dead.length) return stop('agent-died', `the ${dead.map(reviewer => reviewer.agentType).join(' and the ')} of round ${round} returned no result`)
    reviewers.forEach((reviewer, index) => record(reviewer, reviews[index].findings))
    open = ledger.filter(entry => entry.lastRound === round)
    notes = reviews.flatMap(review => review.notes)
    const count = severity => open.filter(finding => finding.severity === severity).length
    const allowedLows = Math.max(1, Math.ceil(limits.lowsPerKloc * lastVerification.addedLines / 1000))
    const counts = { high: count('high'), medium: count('medium'), low: count('low'), allowedLows }
    history.push({ step: 'review', round, ...counts })
    log(`review r${round}: ${counts.high} high, ${counts.medium} medium, ${counts.low} low (${allowedLows} allowed)`)
    if (!counts.high && !counts.medium && counts.low <= allowedLows) return null
    const stuck = open.filter(finding => finding.severity !== 'low' && finding.reviews >= limits.stall)
    if (stuck.length) return stop('stalled', `these findings are still open after ${limits.stall} reviews:\n${findingsText(stuck)}`)
    feedback = `The code review failed. Fix these findings:\n\n${findingsText(open)}`
  }
}

function demoTask() {
  return [
    `${title}: ${input.slug}. Kind: ${kind}. Base commit: ${input.baseSha}. ui: ${input.ui}. Platforms: ${platforms.join(', ') || 'none'}.`,
    ...references,
    '',
    '## Demo spec',
    '',
    input.demo?.spec ?? 'No demo spec: show the highlights only.',
    '',
    '## Gate results',
    '',
    gateSummary(lastVerification),
    '',
    '## Earlier defects',
    '',
    defects ?? 'none',
    '',
    '## Open low findings',
    '',
    open.length ? findingsText(open) : 'none',
    '',
    '## Review notes',
    '',
    notes.length ? notes.map(note => `- ${note}`).join('\n') : 'none',
    '',
    '## Plan',
    '',
    input.plan,
  ].join('\n')
}

function passed(reports) {
  return {
    status: 'passed',
    slug: input.slug,
    branch: input.branch,
    head: lastVerification.head,
    rounds: round,
    gates: lastVerification.gates.map(gate => ({ id: gate.id, status: gate.status })),
    findings: open,
    notes,
    history,
    ...reports,
  }
}

function impactTask() {
  return [
    `${title}: ${input.slug}. Kind: ${kind}. Slug: ${input.slug}. Base: ${input.baseSha}. Head: ${lastVerification.head}.`,
    '',
    '## Plan',
    '',
    input.plan,
  ].join('\n')
}

for (let left = limits.demos; left > 0; left--) {
  const failure = await buildUntilReviewed()
  if (failure) return failure
  if (!showcase) return passed({ demo: null, impact: null })

  demo = await agent(demoTask(), { agentType: 'demo', phase: 'Demo', label: `demo r${round}`, schema: DEMO })
  if (!demo && defects) return stop('agent-died', `the demo of round ${round} returned no result, so these defects are not checked:\n${defects}`)
  const found = demo?.defects ?? []
  history.push({ step: 'demo', round, defects: found.length })
  if (!found.length) {
    const impact = await agent(impactTask(), { agentType: 'impact-analyst', phase: 'Impact analysis', label: `impact r${round}`, schema: IMPACT })
    return passed({
      demo: demo ?? { path: null, media: [], highlights: [], defects: [], problems: ['the demo agent returned no result'] },
      impact: impact ?? NO_IMPACT,
    })
  }
  log(`demo r${round}: ${found.length} defects`)
  defects = defectsText(found)
  feedback = defectFeedback(defects)
}
return stop('demo-exhausted', defects)
