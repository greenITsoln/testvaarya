import { chromium, devices } from '@playwright/test';
import path from 'node:path';
const out = process.argv[2];
const base = (process.argv[3] || 'http://127.0.0.1:5199').replace(/\/$/, '');
const routes = [
  { name: 'home', path: '/' },
  { name: 'company-register-live', path: '/login/company?live=1' },
  { name: 'company-demo', path: '/login/company' },
  { name: 'recipient-login', path: '/login/recipient' },
  { name: 'admin-login', path: '/internal/admin/login' },
  { name: 'company-dashboard', path: '/app/workspace' },
];
(async () => {
  const browser = await chromium.launch();
  const shots = [];
  for (const vp of [
    { tag: 'desktop-1440x900', context: { viewport: { width: 1440, height: 900 } } },
    { tag: 'mobile-390x844', device: devices['iPhone 12'] },
  ]) {
    const context = await browser.newContext(vp.device || vp.context);
    const page = await context.newPage();
    for (const r of routes) {
      const url = base + r.path;
      try {
        await page.goto(url, { waitUntil: 'networkidle', timeout: 60000 });
      } catch {
        await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 60000 });
      }
      const file = path.join(out, `${r.name}-${vp.tag}.png`);
      await page.screenshot({ path: file, fullPage: true });
      const metrics = await page.evaluate(() => {
        const input = document.querySelector('input');
        const btn = document.querySelector('.btn--primary');
        const split = document.querySelector('.auth-split, .login-split, [class*="split"]');
        return {
          inputBorder: input ? getComputedStyle(input).border : null,
          inputPadding: input ? getComputedStyle(input).padding : null,
          btnBg: btn ? getComputedStyle(btn).backgroundColor : null,
          bodyFont: getComputedStyle(document.body).fontFamily.slice(0, 40),
          hasSplitLayout: Boolean(split),
        };
      });
      shots.push({ route: r.name, vp: vp.tag, file, ...metrics, title: await page.title() });
    }
    await context.close();
  }
  await browser.close();
  console.log(JSON.stringify({ base, shots }, null, 2));
})();
