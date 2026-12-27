import { expect, it } from 'vitest'

// Only executed deliberately by tests/kit.test.mjs to prove Vitest surfaces failures.
it('fails by design for harness verification', () => {
  expect(true).toBe(false)
})