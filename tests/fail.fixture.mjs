import test from 'node:test'
import assert from 'node:assert/strict'

test('intentional fixture failure for harness verification', () => {
  assert.ok(false, 'gate harness must surface nonzero exits')
})