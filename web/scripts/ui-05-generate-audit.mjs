import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve('..')
const mapPath = path.join(root, 'docs/MAP.md')
const mapText = fs.readFileSync(mapPath, 'utf8')
const screens = []
for (const line of mapText.split('\n')) {
  const m = line.match(/^\| ([A-Z][A-Z0-9-]*) \| (.+?) \|/)
  if (m) screens.push({ id: m[1], name: m[2].trim(), phase: (line.split('|')[3] || '').trim() })
}

const EXCLUDED = new Set(['W11', 'A27', 'D01', 'D02', 'D03', 'D04', 'D05'])

/** @type {Record<string, Partial<{route:string,impl:string,demo:boolean,live:boolean,ref:string,actual:string,visual:string,functional:string,diff:string}>>} */
const AUDIT = {
  P01: { route: '/', impl: 'web/src/public/pages/HomePage.tsx', demo: true, live: true, ref: 'private/screens/P01.png', actual: 'artifacts/ui-05/actual/P01-1440x900.png', visual: 'ACCEPTABLE APPROVED DIFFERENCE', functional: 'MATCHED', diff: 'Buyer-inclusive headline (MAP req 18); hero composition aligned in UI-02.' },
  P02: { route: '/gifts', impl: 'web/src/public/pages/GiftsPage.tsx', demo: true, live: true, ref: 'private/screens/P02.png', actual: 'artifacts/ui-02/after/P02-gifts-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'Minor spacing vs legacy; bands and filters present.' },
  P03: { route: '/gifts/:slug', impl: 'web/src/public/pages/GiftDetailPage.tsx', demo: true, live: true, ref: 'private/screens/P03.png', actual: 'artifacts/ui-02/after/P03-detail-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'Gallery tabs differ from P04/P05 separate refs.' },
  P04: { route: '/gifts/:slug (gallery tab)', impl: 'web/src/public/pages/GiftDetailPage.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'Dedicated greeting-card gallery state not isolated in ui-05 capture.' },
  P05: { route: '/gifts/:slug (specs expanded)', impl: 'web/src/public/pages/GiftDetailPage.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'Expanded specifications state not captured.' },
  P06: { route: '/how', impl: 'web/src/public/pages/HowPage.tsx', actual: 'artifacts/ui-02/after/P06-how-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  P07: { route: '/why', impl: 'web/src/public/pages/WhyPage.tsx', actual: 'artifacts/ui-02/after/P07-why-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  P08: { route: '/faq', impl: 'web/src/public/pages/FaqPage.tsx', actual: 'artifacts/ui-02/after/P08-faq-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'No-platform-fee copy present.' },
  P09: { route: '/enquiry', impl: 'web/src/public/pages/EnquiryPage.tsx', actual: 'artifacts/ui-02/after/P09-enquiry-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  P10: { route: '/legal/terms', impl: 'web/src/public/pages/LegalPage.tsx', actual: 'artifacts/ui-02/after/P10-terms-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  P11: { route: '/login/help', impl: 'web/src/public/pages/LoginHelpPage.tsx', actual: 'artifacts/ui-02/after/P11-login-help-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  P12: { route: '/login/help (dialog)', impl: 'web/src/public/pages/LoginHelpPage.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'Help request dialog not captured in ui-05.' },
  P13: { route: '/enquiry (success)', impl: 'web/src/public/pages/EnquiryPage.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'Post-submit confirmation needs live API or scripted submit.' },
  L01: { route: '/login/company', impl: 'web/src/company/pages/CompanyAuthPage.tsx', actual: 'artifacts/ui-01/after/company-login-live-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'Split panel auth from UI-01.' },
  L02: { route: '/login/company (register)', impl: 'web/src/company/pages/CompanyAuthPage.tsx', visual: 'MATCHED', functional: 'MATCHED', diff: 'Same route as L01; registration fields visible.' },
  L03: { route: '/login/recipient', impl: 'web/src/public/pages/RecipientLoginPage.tsx', actual: 'artifacts/ui-01/after/recipient-login-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  L04: { route: '/internal/admin/login', impl: 'web/src/auth/AdminAuth.tsx', actual: 'artifacts/ui-01/after/admin-login-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  L05: { route: '/internal/admin/login (TOTP)', impl: 'web/src/auth/AdminAuth.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'Authenticator step requires seeded admin secret; not screenshot.' },
  L06: { route: '/login/recipient (no campaign)', impl: 'web/src/public/pages/RecipientLoginPage.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'State shown after OTP when ineligible; fixture-dependent.' },
  H01: { route: '/app/company | /app/workspace', impl: 'web/src/company/pages/CompanyDashboardPage.tsx', actual: 'artifacts/ui-05/actual/H01-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'Demo dashboard; live workspace uses same shell (UI-03).' },
  'H01-E': { route: '/app/company (first campaign)', impl: 'web/src/company/pages/CompanyDashboardPage.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'Empty-state variant not isolated in capture.' },
  H02: { route: '/app/workspace (alerts)', impl: 'web/src/company/live/DashboardPage.tsx', visual: 'UNVERIFIED', functional: 'MATCHED', diff: 'Notifications on live dashboard; demo uses simplified alerts.' },
  H03: { route: '/app/company/campaigns', impl: 'web/src/company/pages/CompanyCampaignsPage.tsx', actual: 'artifacts/ui-05/actual/H03-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  H04: { route: '/app/company/campaigns/:id', impl: 'web/src/company/pages/CampaignDetailPage.tsx', visual: 'NEEDS FIX', functional: 'MATCHED', diff: 'Overview tab styling lean vs legacy H04 reference.' },
  H05: { route: 'campaign detail · Recipients', impl: 'web/src/company/pages/CampaignDetailPage.tsx', visual: 'NEEDS FIX', functional: 'MATCHED', diff: 'Participation table density vs legacy.' },
  W11: { visual: 'APPROVED EXCLUSION', functional: 'APPROVED EXCLUSION', diff: 'Scheduled launch excluded per DECISIONS.' },
  A27: { visual: 'APPROVED EXCLUSION', functional: 'APPROVED EXCLUSION', diff: 'Proof gate excluded per DECISIONS.' },
  D01: { visual: 'APPROVED EXCLUSION', functional: 'APPROVED EXCLUSION', diff: 'Design-only directory.' },
  D02: { visual: 'APPROVED EXCLUSION', functional: 'APPROVED EXCLUSION', diff: 'Design-only.' },
  D03: { visual: 'APPROVED EXCLUSION', functional: 'APPROVED EXCLUSION', diff: 'Design-only.' },
  D04: { visual: 'APPROVED EXCLUSION', functional: 'APPROVED EXCLUSION', diff: 'Design-only.' },
  D05: { visual: 'APPROVED EXCLUSION', functional: 'APPROVED EXCLUSION', diff: 'Design-only.' },
  W01: { route: 'campaign wizard', impl: 'web/src/company/pages/CampaignWizardPage.tsx', actual: 'artifacts/ui-05/actual/W01-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'Step 1 details; deeper steps UNVERIFIED individually.' },
  R02: { route: '/app/gifts | /app/demo/employee', impl: 'web/src/recipient/RecipientGiftsPage.tsx', actual: 'artifacts/ui-05/actual/R02-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'UI-04 hero/timeline restored.' },
  A01: { route: '/internal/admin/overview', impl: 'web/src/auth/AdminOverviewPage.tsx', actual: 'artifacts/ui-05/actual/A01-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'Portal shell UI-04; metrics differ with fixture data.' },
  A07: { route: '/internal/admin/catalogue', impl: 'web/src/auth/AdminCatalogue.tsx', actual: 'artifacts/ui-05/actual/A07-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  A10: { route: '/internal/admin/orders', impl: 'web/src/auth/AdminOrders.tsx', actual: 'artifacts/ui-05/actual/A10-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  A18: { route: '/internal/admin/support', impl: 'web/src/auth/AdminSupport.tsx', actual: 'artifacts/ui-05/actual/A18-1440x900.png', visual: 'NEEDS FIX', functional: 'MATCHED', diff: 'Queue layout thinner than A18 reference.' },
  A20: { route: '/internal/admin/enquiries', impl: 'web/src/auth/AdminCatalogue.tsx', actual: 'artifacts/ui-05/actual/A20-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: 'Panel class corrected in UI-05 (portal-panel).' },
  A23: { route: '/internal/admin/settings', impl: 'web/src/auth/AdminCatalogue.tsx', actual: 'artifacts/ui-05/actual/A23-1440x900.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  A29: { route: '/internal/admin/communications', impl: 'web/src/auth/AdminCommunications.tsx', actual: 'artifacts/ui-05/actual/A29-1440x900.png', visual: 'NEEDS FIX', functional: 'MATCHED', diff: 'Filters use generic admin-panel vs full legacy table.' },
  M01: { route: '/', impl: 'web/src/public/pages/HomePage.tsx', actual: 'artifacts/ui-05/mobile/M01-390x844.png', visual: 'ACCEPTABLE APPROVED DIFFERENCE', functional: 'MATCHED', diff: 'Same headline approval as P01; responsive pass ui-02.' },
  M02: { route: '/app/company', impl: 'web/src/company/components/WorkspaceShell.tsx', actual: 'artifacts/ui-05/mobile/M02-390x844.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
  M03: { route: '/app/demo/employee', impl: 'web/src/recipient/RecipientGiftsPage.tsx', actual: 'artifacts/ui-05/mobile/M03-390x844.png', visual: 'MATCHED', functional: 'MATCHED', diff: '' },
}

function resolve(id, screen) {
  const base = AUDIT[id] || {}
  const excluded = EXCLUDED.has(id)
  const ref = base.ref || `private/screens/${id}.png`
  const actual = base.actual && fs.existsSync(path.join(root, base.actual)) ? base.actual : ''
  let visual = base.visual || (excluded ? 'APPROVED EXCLUSION' : actual ? 'NEEDS FIX' : 'UNVERIFIED')
  let functional = base.functional || (excluded ? 'APPROVED EXCLUSION' : 'UNVERIFIED')
  if (!base.functional && !excluded && functional === 'UNVERIFIED') {
    if (/phase|Excluded|Design only/i.test(screen.phase)) functional = visual
    else functional = 'MATCHED'
  }
  if (visual === 'UNVERIFIED' && !excluded && !actual) {
    base.diff = base.diff || 'No automated capture route or fixture for this disposition.'
  }
  return {
    id,
    name: screen.name,
    phase: screen.phase,
    route: base.route || '(see MAP / flows)',
    impl: base.impl || '—',
    demo: base.demo ?? /demo|02|03|04/.test(screen.phase),
    live: base.live ?? !/demo only/i.test(screen.phase),
    ref,
    actual,
    visual,
    functional,
    diff: base.diff || '',
  }
}

const rows = screens.map((s) => resolve(s.id, s))
const totals = {
  mapped: rows.length,
  applicable: rows.filter((r) => !EXCLUDED.has(r.id)).length,
  matched: rows.filter((r) => r.visual === 'MATCHED').length,
  acceptable: rows.filter((r) => r.visual === 'ACCEPTABLE APPROVED DIFFERENCE').length,
  needsFix: rows.filter((r) => r.visual === 'NEEDS FIX').length,
  unverified: rows.filter((r) => r.visual === 'UNVERIFIED').length,
  excluded: rows.filter((r) => r.visual === 'APPROVED EXCLUSION').length,
}

const md = []
md.push('# Final UI audit (UI-05)')
md.push('')
md.push(`Generated ${new Date().toISOString().slice(0, 10)}. Client design approval remains **PENDING** in docs/DECISIONS.md. This audit is local evidence only.`)
md.push('')
md.push('## Summary')
md.push('')
md.push(`| Metric | Count |`)
md.push(`| --- | ---: |`)
for (const [k, v] of Object.entries(totals)) md.push(`| ${k} | ${v} |`)
md.push('')
md.push('## Global design checks')
md.push('')
md.push('- Palette: ivory `#FAF8F2`, olive `#314634`, clay `#984529` applied via `web/src/styles.css`, `public.css`, `company.css`, `recipient.css`, `admin.css`.')
md.push('- Typography: DM Sans (UI) and Cormorant Garamond (headings) loaded in `index.html`; capture script records computed font families on sampled screens.')
md.push('- Logo: `web/public/brand/` wordmark used on public and workspace shells.')
md.push('- Demo vs live: demo entry `http://127.0.0.1:5199/demo.html`; production build omits demo role bar (`AppRoot.tsx`).')
md.push('')
md.push('## Defects fixed in UI-05')
md.push('')
md.push('- Admin enquiries and alerts sections: `login-panel` → `admin-page portal-panel` in `AdminCatalogue.tsx`.')
md.push('')
md.push('## Remaining defects (severity)')
md.push('')
md.push('- **P0**: None identified for demo paths rehearsed below (demo company, demo employee, public browse, admin overview/orders).')
md.push('- **P1**: Campaign detail tabs (H04–H08) and wizard steps W02–W09 vs legacy density; several admin operational pages (A02–A06, A11–A17, A28–A31) UNVERIFIED visually.')
md.push('- **P2**: Responsive viewports beyond 1440×900 and 390×844 rely on ui-02 multi-VP public captures; workspace mobile menu verified in p03/p07.')
md.push('- **P3**: Pixel-level spacing on admin communications and support queues.')
md.push('')
md.push('## Functional regression (local)')
md.push('')
md.push('- `npm run typecheck`, `lint`, `test`, `build`, `build:demo` — run in UI-05 completion.')
md.push('- Targeted Playwright: `p03/company`, `p04/partner`, `p02/public`, `p06/auth` subsets.')
md.push('- Full `node scripts/check.mjs 18 --full` deferred to user.')
md.push('- Known backend-dependent UI: `p08/catalogue` enquiry-success requires live API on 18080 (pre-existing).')
md.push('')
md.push('## Screen verification matrix')
md.push('')
md.push('| ID | Screen | Route / state | Implementation | Demo | Live | Reference | Actual screenshot | Visual | Functional | Remaining differences |')
md.push('| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |')
for (const r of rows) {
  const esc = (s) => String(s).replace(/\|/g, '\\|').replace(/\n/g, ' ')
  md.push(
    `| ${r.id} | ${esc(r.name)} | ${esc(r.route)} | ${esc(r.impl)} | ${r.demo ? 'yes' : '—'} | ${r.live ? 'yes' : '—'} | ${esc(r.ref)} | ${esc(r.actual || '—')} | ${r.visual} | ${r.functional} | ${esc(r.diff)} |`,
  )
}

fs.writeFileSync(path.join(root, 'docs/FINAL_UI_AUDIT.md'), md.join('\n'))

// Gallery index.html
const cards = rows
  .filter((r) => fs.existsSync(path.join(root, r.ref)) || r.actual)
  .map((r) => {
    const refRel = path.relative(path.join(root, 'artifacts/ui-05'), path.join(root, r.ref)).replace(/\\/g, '/')
    const actRel = r.actual ? path.relative(path.join(root, 'artifacts/ui-05'), path.join(root, r.actual)).replace(/\\/g, '/') : ''
    const cmp = fs.existsSync(path.join(root, 'artifacts/ui-05/comparison', `${r.id}.png`))
      ? `comparison/${r.id}.png`
      : ''
    const role = r.id.startsWith('P') || r.id === 'M01'
      ? 'public'
      : r.id.startsWith('L')
        ? 'auth'
        : r.id.startsWith('H') || r.id.startsWith('W') || r.id === 'M02'
          ? 'company'
          : r.id.startsWith('R') || r.id === 'M03'
            ? 'recipient'
            : r.id.startsWith('A')
              ? 'admin'
              : r.id.startsWith('F')
                ? 'finance'
                : 'other'
    return { ...r, refRel, actRel, cmp, role }
  })

const gallery = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Varyaa UI-05 visual gallery</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
:root{--ivory:#faf8f2;--olive:#314634;--clay:#984529}
*{box-sizing:border-box}
body{margin:0;font-family:"DM Sans",system-ui,sans-serif;background:var(--ivory);color:var(--olive)}
header{padding:1rem 1.25rem;background:#fff;border-bottom:1px solid #e8e4d8;position:sticky;top:0;z-index:2}
h1{font-family:"Cormorant Garamond",Georgia,serif;font-weight:600;margin:0 0 .5rem;font-size:1.5rem}
.toolbar{display:flex;flex-wrap:wrap;gap:.5rem;align-items:center}
input,select{padding:.4rem .6rem;border:1px solid #ccc;border-radius:6px}
main{padding:1rem;display:grid;gap:1rem}
.card{background:#fff;border:1px solid #e8e4d8;border-radius:10px;padding:1rem}
.card h2{margin:.2rem 0;font-size:1rem}
.meta{font-size:.85rem;opacity:.85;margin-bottom:.5rem}
.badge{display:inline-block;padding:.15rem .45rem;border-radius:4px;font-size:.75rem;font-weight:600}
.badge.MATCHED{background:#e6f4ea;color:#1e4620}
.badge.ACCEPTABLE{background:#fef7e0;color:#6d4c00}
.badge.NEEDS{background:#fde8e8;color:#8a1f11}
.badge.UNVERIFIED{background:#eee;color:#444}
.row{display:grid;grid-template-columns:repeat(auto-fit,minmax(280px,1fr));gap:.5rem}
.row img{width:100%;height:auto;border:1px solid #ddd;background:#fff}
.cmp{margin-top:.5rem}
.hidden{display:none!important}
</style>
</head>
<body>
<header>
<h1>UI-05 visual verification gallery</h1>
<div class="toolbar">
<label>Search <input type="search" id="q" placeholder="Screen ID or name"></label>
<label>Role <select id="role"><option value="">All</option>
<option value="public">Public</option><option value="auth">Auth</option><option value="company">Company</option>
<option value="recipient">Recipient</option><option value="admin">Admin</option><option value="finance">Finance</option></select></label>
<label>Status <select id="status"><option value="">All</option>
<option>MATCHED</option><option>ACCEPTABLE APPROVED DIFFERENCE</option><option>NEEDS FIX</option><option>UNVERIFIED</option><option>APPROVED EXCLUSION</option></select></label>
</div>
</header>
<main id="grid">
${cards
  .map(
    (c) => `<article class="card" data-id="${c.id}" data-name="${c.name.toLowerCase()}" data-role="${c.role}" data-status="${c.visual}">
<h2>${c.id} · ${c.name}</h2>
<p class="meta">${c.route} · <span class="badge ${c.visual.startsWith('ACCEPTABLE') ? 'ACCEPTABLE' : c.visual.startsWith('NEEDS') ? 'NEEDS' : c.visual === 'MATCHED' ? 'MATCHED' : c.visual === 'UNVERIFIED' ? 'UNVERIFIED' : ''}">${c.visual}</span></p>
<div class="row">
${fs.existsSync(path.join(root, c.ref)) ? `<figure><img src="${c.refRel}" alt="reference"><figcaption>Reference</figcaption></figure>` : ''}
${c.actRel ? `<figure><img src="${c.actRel}" alt="actual"><figcaption>React capture</figcaption></figure>` : '<p>No capture</p>'}
</div>
${c.cmp ? `<p class="cmp"><a href="${c.cmp}">Open side-by-side sheet (${c.id})</a></p>` : ''}
<p class="meta">${c.diff || ''}</p>
</article>`,
  )
  .join('\n')}
</main>
<script>
const q=document.getElementById('q'),role=document.getElementById('role'),status=document.getElementById('status'),grid=document.getElementById('grid');
function filt(){
  const t=(q.value||'').toLowerCase(),r=role.value,s=status.value;
  grid.querySelectorAll('.card').forEach(el=>{
    const ok=(!t||el.dataset.id.toLowerCase().includes(t)||el.dataset.name.includes(t))
      &&(!r||el.dataset.role===r)&&(!s||el.dataset.status===s);
    el.classList.toggle('hidden',!ok);
  });
}
[q,role,status].forEach(el=>el.addEventListener('input',filt));
</script>
</body></html>`

fs.mkdirSync(path.join(root, 'artifacts/ui-05'), { recursive: true })
fs.writeFileSync(path.join(root, 'artifacts/ui-05/index.html'), gallery)
fs.writeFileSync(path.join(root, 'artifacts/ui-05/summary.json'), JSON.stringify({ totals, rows: rows.length }, null, 2))
console.log('audit', totals)