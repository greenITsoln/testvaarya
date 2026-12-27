// Phase 04: copy into web/e2e/p04/partner.spec.ts. Keep the test IDs on actual
// controls. / starts a fresh isolated demo. Never run this against a live service.
import { expect, test } from '@playwright/test'

test('fund, invite, choose once, acknowledge, fulfil and reset', async ({ page, baseURL }) => {
  if (!baseURL || !['localhost','127.0.0.1'].includes(new URL(baseURL).hostname))
    throw new Error('Use the private local demo server')
  const origin = new URL(baseURL).origin
  const external: string[] = []
  await page.route('**/*', async route => {
    const url = new URL(route.request().url())
    if (['http:', 'https:'].includes(url.protocol) && url.origin !== origin) {
      external.push(url.origin)
      return route.abort()
    }
    return route.continue()
  })
  const get = (id:string) => page.getByTestId(id)
  const click = (id:string) => get(id).click()
  await page.goto('/')
  await expect(get('demo-banner')).toBeVisible()
  await click('start-campaign')
  await click('sample-owner')
  await click('new-campaign')
  await click('sample-campaign') // loads reviewed fictional fields, personal delivery
  await expect(get('participant-count')).toHaveText('10')
  await expect(get('gift-subtotal')).toHaveAttribute('data-paise','1700000')
  await click('submit-quote')
  await expect(get('campaign-state')).toHaveText(/awaiting payment/i)
  await click('simulate-capture')
  await expect(get('campaign-state')).toHaveText(/^live$/i)
  await click('demo-admin')
  await click('pending-invites')
  await click('mark-first-sent')
  await expect(get('unsent-count')).toHaveText('9')
  await click('demo-employee')
  await expect(get('eligible-gifts')).not.toContainText(/₹|INR/)
  await click('choose-first-gift') // fixture with no variant
  await get('home-address').fill('42 Fictional Lane')
  await get('home-pin').fill('000000')
  await click('review-choice')
  await expect(get('pin-error')).toContainText('9511461158')
  await get('home-pin').fill('226010')
  await click('review-choice')
  await click('confirm-choice')
  await expect(get('order-reference')).not.toBeEmpty()
  await click('send-thanks')
  await click('demo-company')
  await expect(get('selected-count')).toHaveText('1')
  await expect(get('thank-you')).toBeVisible()
  await expect(page.locator('body')).not.toContainText('42 Fictional Lane')
  await click('demo-admin')
  await click('orders')
  await click('confirm-first-order')
  await click('demo-employee')
  await expect(get('order-status')).toHaveText(/order confirmed/i)
  await expect(get('choose-first-gift')).toHaveCount(0)
  await click('demo-reset')
  await expect(get('start-campaign')).toBeVisible()
  expect(external).toEqual([])
})
