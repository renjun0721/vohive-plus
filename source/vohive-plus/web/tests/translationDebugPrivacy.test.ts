import assert from 'node:assert/strict'
import test from 'node:test'
import { debugCollector } from '../src/debug/collector.ts'

test('a failed translation settings request does not copy the API key into diagnostics', () => {
  debugCollector.clearAll()
  debugCollector.recordApiError({
    isAxiosError: true, message: 'Request failed',
    config: { method: 'put', url: '/phone/translation', data: '{"api_key":"fixture-sensitive"}', headers: { Authorization: 'Bearer fixture-auth' } },
    response: { status: 400, data: { error: '配置失败' } }
  })
  const exported = JSON.stringify(debugCollector.sanitizedSnapshot())
  assert.ok(exported.includes('配置失败'))
  assert.ok(!exported.includes('fixture-sensitive'))
  assert.ok(!exported.includes('fixture-auth'))
  debugCollector.clearAll()
})
