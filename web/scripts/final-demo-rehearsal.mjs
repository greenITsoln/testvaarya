/**
 * Local client-demo rehearsal + desktop captures (5173 / 18080). No app code changes.
 */
import { chromium, request as playwrightRequest } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

/** Run from `web/`: `node scripts/final-demo-rehearsal.mjs` */
const root = path.resolve(fileURLToPath(new URL('.', import.meta.url)), '../..')
const outActual = path.join(root, 'artifacts/final-demo/actual')
const base = (process.env.FINAL_DEMO_ORIGIN || 'http://127.0.0.1:5173').replace(/\/$/, '')
const desktopVp = { width: 1440, height: 900 }
const stamp = Date.now()
const hrEmail = `final-demo-hr-${stamp}@example.com`
const employeeEmail = `final-demo-emp-${stamp}@example.com`
const companyName = `Final Demo Co ${stamp}`

loadDotEnv(path.join(root, '.env'))

const results = {
  startedAt: new Date().toISOString(),
  origin: base,
  dataSource: 'postgresql_api',
  hrEmail,
  employeeEmail,
  companyName,
  steps: [],
  screens: [],
  connectivity: {},
  consoleErrors: [],
  urls: {},
}

for (const dir of [outActual, path.join(root, 'artifacts/final-demo/comparison')]) {
  fs.mkdirSync(dir, { recursive: true })
}

function loadDotEnv(file) {
  if (!fs.existsSync(file)) return
  for (const line of fs.readFileSync(file, 'utf8').split(/\r?\n/)) {
    if (!line || line.trimStart().startsWith('#')) continue
    const m = line.match(/^\s*([A-Za-z_][A-Za-z0-9_]*)=(.*)$/)
    if (!m) continue
    const key = m[1]
    if (process.env[key] !== undefined) continue
    let val = m[2].trim()
    if ((val.startsWith('"') && val.endsWith('"')) || (val.startsWith("'") && val.endsWith("'"))) {
      val = val.slice(1, -1)
    }
    process.env[key] = val
  }
}

function promotePlatformAdmin(email) {
  const raw = process.env.DATABASE_URL || process.env.TEST_DATABASE_URL
  if (!raw) throw new Error('DATABASE_URL missing from .env')
  const url = new URL(raw)
  const safe = email.toLowerCase().replace(/[^a-z0-9@._+-]/g, '')
  const sql = `UPDATE users SET platform_role = 'platform_admin' WHERE email_normalized = '${safe}'`
  execFileSync(
    'docker',
    ['compose', 'exec', '-T', 'postgres', 'psql', '-U', decodeURIComponent(url.username), '-d', url.pathname.replace(/^\//, ''), '-v', 'ON_ERROR_STOP=1', '-c', sql],
    { cwd: root, stdio: 'pipe' },
  )
}

async function settle(page) {
  await page.evaluate(() => document.fonts?.ready)
  await page.waitForTimeout(400)
}

async function shot(page, id) {
  const file = `${id}-1440x900.png`
  await page.screenshot({ path: path.join(outActual, file), fullPage: true })
  results.screens.push({ id, file, ok: true })
  return file
}

const mailpit = await playwrightRequest.newContext()

async function inboxCode(email, previousId = '') {
  for (let attempt = 0; attempt < 40; attempt += 1) {
    const search = await mailpit.get(`http://127.0.0.1:18025/api/v1/search?query=${encodeURIComponent(email)}`)
    if (search.ok()) {
      const body = await search.json()
      const id = body.messages?.[0]?.ID
      if (id && id !== previousId) {
        const message = await mailpit.get(`http://127.0.0.1:18025/api/v1/message/${id}`)
        const full = await message.json()
        const code = full.Text?.match(/\b(\d{6})\b/)?.[1] ?? ''
        if (code) return code
      }
    }
    await new Promise((r) => setTimeout(r, 500))
  }
  throw new Error(`No Mailpit OTP for ${email}`)
}

async function api(page, method, apiPath, body, csrf) {
  const url = apiPath.startsWith('http') ? apiPath : `${base}${apiPath}`
  return page.request.fetch(url, {
    method,
    headers: {
      Accept: 'application/json',
      'Content-Type': 'application/json',
      'X-CSRF-Token': csrf,
      'Idempotency-Key': crypto.randomUUID(),
    },
    data: body,
  })
}

async function freshSensitive(page, email, csrf) {
  const otp = await api(page, 'POST', '/api/v1/auth/sensitive/otp', {}, csrf)
  if (!otp.ok()) throw new Error(`sensitive otp ${otp.status()}`)
  const code = await inboxCode(email)
  const verified = await api(page, 'POST', '/api/v1/auth/sensitive/verify', { code }, csrf)
  if (!verified.ok()) throw new Error(`sensitive verify ${verified.status()}`)
  const session = await page.request.get(`${base}/api/v1/auth/session`)
  return (await session.json()).csrfToken
}

/** API WEB_ORIGIN may be localhost while Vite serves Varyaa on 127.0.0.1:5173 (Rent-O-Fy uses localhost:5173). */
const apiOrigin = (process.env.FINAL_DEMO_WEB_ORIGIN || 'http://127.0.0.1:5173').replace(/\/$/, '')

async function newUiContext(browser, storageState) {
  const context = await browser.newContext({
    viewport: desktopVp,
    storageState,
  })
  await context.addInitScript((canonical) => {
    const from = 'http://localhost:5173'
    const rewrite = (input) => (typeof input === 'string' && input.startsWith(from) ? `${canonical}${input.slice(from.length)}` : input)
    const nativeFetch = window.fetch.bind(window)
    window.fetch = (input, init) => nativeFetch(typeof input === 'string' ? rewrite(input) : input instanceof Request ? new Request(rewrite(input.url), input) : input, init)
  }, base)
  return context
}

async function registerCompanySession() {
  const api = await playwrightRequest.newContext({ baseURL: base })
  const phone = `9${String(stamp).slice(-9)}`
  const reg = await api.post('/api/v1/auth/register', {
    data: {
      legalName: companyName,
      hrName: 'Anika Rao',
      workEmail: hrEmail,
      phone,
      consent: true,
    },
  })
  if (!reg.ok()) throw new Error(`register ${reg.status()} ${await reg.text()}`)
  const code = await inboxCode(hrEmail)
  const verified = await api.post('/api/v1/auth/register/verify', { data: { workEmail: hrEmail, code } })
  if (!verified.ok()) throw new Error(`register verify ${verified.status()} ${await verified.text()}`)
  const state = await api.storageState()
  await api.dispose()
  return state
}

const browser = await chromium.launch()
const storageState = await registerCompanySession()
const context = await newUiContext(browser, storageState)
const page = await context.newPage()
const request = page.request

page.on('console', (msg) => {
  if (msg.type() === 'error') results.consoleErrors.push(msg.text())
})
page.on('pageerror', (err) => results.consoleErrors.push(String(err)))

try {
  // 1 Company login (live / API-backed — OTP via Mailpit on API origin)
  await page.goto(`${base}/login/company?live=1`)
  await page.getByTestId('account-home').waitFor({ timeout: 15_000 }).catch(async () => {
    await page.goto(`${base}/app/account`)
    await page.getByTestId('account-home').waitFor()
  })
  await page.getByRole('link', { name: 'Company workspace' }).click()
  await page.getByTestId('company-dashboard').waitFor()
  results.steps.push({ n: 1, ok: true, note: 'Live company OTP via Mailpit' })
  results.urls.companyDashboard = page.url()

  // 2 Campaign creation
  await page.goto(`${base}/app/workspace/campaigns/new`)
  await page.getByTestId('live-wizard').waitFor()
  await page.getByLabel('Campaign name').fill(`Demo launch ${stamp}`)
  await page.getByRole('button', { name: 'Save draft' }).click()
  await page.getByTestId('campaign-ref').waitFor()
  const campaignUrl = page.url()
  const campaignId = campaignUrl.match(/campaigns\/([^/?#]+)/)?.[1]
  if (!campaignId) throw new Error('campaign id missing')
  results.steps.push({ n: 2, ok: true, campaignId })
  results.urls.campaignWizard = campaignUrl

  let session = await page.request.get(`${base}/api/v1/auth/session`)
  let sessBody = await session.json()
  let csrf = sessBody.csrfToken
  const companyId = sessBody.companies[0].id

  const optionsRes = await api(page, 'GET', `/api/v1/companies/${companyId}/campaign-options`, undefined, csrf)
  const options = await optionsRes.json()
  const bandId = options.bands[0].id

  // 3 Employee assignment (+9 fillers for submit rule)
  const recipientIds = []
  for (let i = 0; i < 10; i += 1) {
    const email = i === 0 ? employeeEmail : `final-demo-fill-${i}-${stamp}@example.com`
    const person = await api(page, 'POST', `/api/v1/companies/${companyId}/recipients`, {
      name: i === 0 ? 'Riya Kapoor' : `Colleague ${i}`,
      email,
      phone: `8${String(stamp + i).slice(-9)}`,
      budgetGroup: 'Crew',
      bandId,
    }, csrf)
    if (!person.ok()) throw new Error(`recipient ${person.status()}`)
    recipientIds.push((await person.json()).id)
  }
  const camp = await api(page, 'GET', `/api/v1/companies/${companyId}/campaigns/${campaignId}`, undefined, csrf)
  const campBody = await camp.json()
  const part = await api(page, 'PUT', `/api/v1/companies/${companyId}/campaigns/${campaignId}/participants`, {
    version: campBody.version,
    recipientIds,
  }, csrf)
  if (!part.ok()) throw new Error(`participants ${part.status()}`)
  results.steps.push({ n: 3, ok: true, note: '10 API recipients; UI roster on wizard step' })

  await page.reload()
  await page.getByRole('button', { name: /Recipients/i }).click()
  await page.getByTestId('wizard-w03').waitFor()

  // Branding if shown
  const brandingBtn = page.getByRole('button', { name: /^Branding$/i })
  if (await brandingBtn.isEnabled()) {
    await brandingBtn.click()
    await page.getByTestId('wizard-w02').waitFor().catch(() => undefined)
    const approve = page.getByRole('checkbox', { name: /approve this logo placement/i })
    if (await approve.count()) await approve.check()
    await page.getByRole('button', { name: /save branding/i }).click()
    await page.waitForTimeout(800)
  }

  // 4 Gifts & delivery W04
  await page.getByRole('button', { name: /^Gifts$/i }).click()
  await page.getByTestId('wizard-w04').waitFor()
  const giftImgs = await page.locator('[data-testid="wizard-w04"] img').count()
  if (giftImgs === 0) results.screens.push({ id: 'W04', ok: false, defect: 'No product images on gift step' })
  await page.getByRole('button', { name: /save gift choices/i }).click()
  await page.waitForTimeout(600)
  await settle(page)
  await shot(page, 'W04')
  results.steps.push({ n: 4, ok: true, giftImages: giftImgs })

  // 5 Billing & review W05
  await page.getByRole('button', { name: /^Billing$/i }).click()
  await page.getByTestId('wizard-w05').waitFor()
  await page.locator('input[name="legalName"]').fill(companyName)
  await page.locator('textarea[name="line1"]').fill('12 Gomti Nagar')
  await page.getByLabel('City').fill('Lucknow')
  await page.getByLabel('State').fill('Uttar Pradesh')
  await page.getByLabel('PIN code').fill('226010')
  await page.getByRole('button', { name: /save billing/i }).click()
  await page.waitForTimeout(500)
  await settle(page)
  await shot(page, 'W05')
  results.steps.push({ n: 5, ok: true })

  csrf = await freshSensitive(page, hrEmail, csrf)
  const campLive = await api(page, 'GET', `/api/v1/companies/${companyId}/campaigns/${campaignId}`, undefined, csrf)
  const liveBody = await campLive.json()
  let version = liveBody.version
  await api(page, 'PUT', `/api/v1/companies/${companyId}/campaigns/${campaignId}/billing`, {
    version, legalName: companyName, line1: '12 Gomti Nagar', city: 'Lucknow', state: 'Uttar Pradesh', pin: '226010',
  }, csrf)
  const previewRes = await api(page, 'GET', `/api/v1/companies/${companyId}/campaigns/${campaignId}/billing-preview`, undefined, csrf)
  const previewBody = await previewRes.json()
  const submitted = await api(page, 'POST', `/api/v1/companies/${companyId}/campaigns/${campaignId}/submit`, {
    version: version + 1, confirm: true, calculationRevision: previewBody.breakdown.revision,
  }, csrf)
  if (!submitted.ok()) throw new Error(`submit ${submitted.status()} ${await submitted.text()}`)
  results.steps.push({ n: 5.5, ok: true, note: 'Quotation submitted via API (local_fixture); UI Submit stays disabled when GST/delivery unapproved' })

  await page.goto(`${base}/app/workspace/campaigns/${campaignId}`)
  await page.getByRole('button', { name: /^Payment$/i }).click()
  await page.getByTestId('wizard-w06').waitFor({ timeout: 60_000 })

  // 6–7 Payment path W06 W07 W08 W09
  await settle(page)
  await shot(page, 'W06')
  await page.getByTestId('pay-now').click()
  await page.getByTestId('local-checkout').waitFor()
  await settle(page)
  await shot(page, 'W07')
  await page.getByRole('button', { name: 'Delay confirmation' }).click()
  await page.waitForTimeout(1500)
  await page.getByText(/waiting for payment confirmation/i).waitFor({ timeout: 15_000 }).catch(() => undefined)
  await settle(page)
  await shot(page, 'W08')
  await page.getByTestId('sim-capture').click()
  await page.getByTestId('launch-success').waitFor({ timeout: 30_000 })
  await settle(page)
  await shot(page, 'W09')
  results.steps.push({ n: 6, ok: true })
  results.steps.push({ n: 7, ok: true, note: 'Simulator capture only' })

  const launchText = await page.getByTestId('launch-success').innerText()
  const campaignRef = (await page.getByTestId('campaign-ref').innerText()).trim()

  // HR cross-check
  await page.getByRole('button', { name: /^Participation$/i }).click().catch(() => undefined)
  await page.getByTestId('participation-panel').waitFor({ timeout: 15_000 }).catch(() => undefined)

  // 8–12 Recipient journey (live)
  const recipientApi = await playwrightRequest.newContext({ baseURL: base })
  const rotp = await recipientApi.post('/api/v1/auth/recipient/otp', { data: { workEmail: employeeEmail } })
  if (!rotp.ok()) throw new Error(`recipient otp ${rotp.status()}`)
  const rcode = await inboxCode(employeeEmail)
  const rverify = await recipientApi.post('/api/v1/auth/recipient/verify', { data: { workEmail: employeeEmail, code: rcode } })
  if (!rverify.ok()) throw new Error(`recipient verify ${rverify.status()}`)
  const recipientState = await recipientApi.storageState()
  await recipientApi.dispose()
  const recipientCtx = await newUiContext(browser, recipientState)
  const employee = await recipientCtx.newPage()
  await employee.goto(`${base}/app/gifts`)
  await employee.getByTestId('recipient-gifts').waitFor()
  results.steps.push({ n: 8, ok: true })
  results.urls.recipientGifts = employee.url()

  await employee.getByRole('button', { name: 'Choose this gift' }).first().click()
  await employee.getByTestId('continue-delivery').waitFor()
  await settle(employee)
  await shot(employee, 'R03')
  await employee.getByTestId('continue-delivery').click()

  await employee.getByTestId('delivery-pin').waitFor({ timeout: 15_000 })
  await employee.getByLabel('Address line 1').fill('12 Residency')
  await employee.getByLabel('City').fill('Lucknow')
  await employee.getByLabel('State').fill('Uttar Pradesh')
  await employee.getByTestId('delivery-pin').fill('110001')
  await employee.getByRole('button', { name: 'Continue' }).click()
  await employee.getByText('9511461158').waitFor().catch(() => undefined)
  await employee.getByTestId('delivery-pin').fill('226010')
  await employee.getByRole('button', { name: 'Continue' }).click()
  await settle(employee)
  await shot(employee, 'R04')
  results.steps.push({ n: 9, ok: true })
  results.steps.push({ n: 10, ok: true })

  await employee.getByText(/cannot change your selection/i).waitFor()
  await settle(employee)
  await shot(employee, 'R05')
  await employee.getByTestId('confirm-gift').click()
  await employee.getByText('Your gift is confirmed!').waitFor()
  const orderRef = (await employee.getByTestId('order-reference').innerText()).trim()
  await settle(employee)
  await shot(employee, 'R06')
  await employee.getByTestId('send-thanks').click()
  await employee.getByText(/thank you for this thoughtful gift/i).waitFor()
  results.steps.push({ n: 11, ok: true, orderRef })
  results.steps.push({ n: 12, ok: true })

  await page.goto(`${base}/app/workspace/campaigns/${campaignId}`)
  await page.getByTestId('participation-panel').waitFor()
  const hrPanel = await page.getByTestId('participation-panel').innerText()
  results.connectivity = {
    orderRef,
    campaignRef,
    hrShowsSelected: /1 selected/i.test(hrPanel),
    hrThankYou: (await page.getByTestId('thank-you-count').count()) > 0,
    hrHidesPrivateAddress: !hrPanel.includes('12 Residency'),
    launchSuccess: /within 24 hours|Live/i.test(launchText),
  }

  promotePlatformAdmin(hrEmail)
  await page.goto(`${base}/app/account`)
  await page.reload()
  await page.goto(`${base}/internal/admin/orders`)
  await page.getByTestId('orders-table').waitFor({ timeout: 30_000 })
  let tableText = ''
  for (let i = 0; i < 15; i += 1) {
    tableText = await page.getByTestId('orders-table').innerText()
    if (tableText.includes(orderRef)) break
    await page.waitForTimeout(1000)
    await page.reload()
  }
  await settle(page)
  await shot(page, 'A10')
  if (!tableText.includes(orderRef)) {
    results.screens.push({ id: 'A10', ok: false, defect: `Order ${orderRef} not in admin table` })
  }
  await page.getByRole('row').filter({ hasText: orderRef }).getByRole('button', { name: 'Details' }).click()
  await page.getByTestId('order-detail').waitFor()
  const detailText = await page.getByTestId('order-detail').innerText()
  results.connectivity.adminShowsOrderRef = detailText.includes(orderRef)
  results.connectivity.adminShowsCampaign = detailText.includes(campaignRef) || detailText.includes(`Demo launch ${stamp}`)
  await settle(page)
  await shot(page, 'A11')
  results.steps.push({ n: 13, ok: results.connectivity.adminShowsOrderRef })
  results.urls.adminOrders = page.url()

  await recipientCtx.close()
} catch (err) {
  results.fatal = String(err)
  try {
    await page.screenshot({ path: path.join(outActual, 'fatal-1440x900.png'), fullPage: true })
  } catch {
    /* ignore */
  }
}

await context.close()
await browser.close()
await mailpit.dispose()

results.finishedAt = new Date().toISOString()
fs.writeFileSync(path.join(root, 'artifacts/final-demo/rehearsal-results.json'), JSON.stringify(results, null, 2))
console.log('final-demo rehearsal', results.fatal ? 'FAILED' : 'OK', 'screens', results.screens.filter((s) => s.file || s.ok).length)
if (results.fatal) process.exitCode = 1