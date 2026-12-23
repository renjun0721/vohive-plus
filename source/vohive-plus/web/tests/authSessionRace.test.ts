import assert from 'node:assert/strict'
import test from 'node:test'
import { createPinia, setActivePinia } from 'pinia'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'

const saved = new Map<string, string>()
const storage = {
  getItem: (key: string) => saved.get(key) ?? null,
  setItem: (key: string, value: string) => { saved.set(key, value) },
  removeItem: (key: string) => { saved.delete(key) }
}
Object.defineProperty(globalThis, 'localStorage', { value: storage, configurable: true })
Object.defineProperty(globalThis, 'sessionStorage', { value: storage, configurable: true })
Object.defineProperty(globalThis, 'window', { value: { location: { hash: '#/phone' } }, configurable: true })
const { api, useAuthStore } = await import('../src/stores/auth')

function unauthorized(config: InternalAxiosRequestConfig) {
  return new AxiosError('Unauthorized', 'ERR_BAD_REQUEST', config, undefined,
    { status: 401, statusText: 'Unauthorized', headers: {}, config, data: {} })
}

test('late expired-session response cannot log out a replacement login', async () => {
  setActivePinia(createPinia())
  const auth = useAuthStore()
  auth.applyToken('expired-test-session')
  let rejectOld!: (reason: unknown) => void
  let dispatched!: () => void
  const ready = new Promise<void>(resolve => { dispatched = resolve })
  api.defaults.adapter = config => new Promise((_, reject) => {
    rejectOld = () => reject(unauthorized(config))
    dispatched()
  })
  const pending = api.get('/system/time').catch(error => error)
  await ready
  auth.applyToken('replacement-test-session')
  rejectOld(undefined)
  await pending
  assert.equal(auth.token, 'replacement-test-session')
  assert.equal(window.location.hash, '#/phone')
})

test('current-session 401 still logs out and keeps the destination', async () => {
  setActivePinia(createPinia())
  const auth = useAuthStore()
  auth.applyToken('invalid-test-session')
  window.location.hash = '#/phone'
  api.defaults.adapter = config => Promise.reject(unauthorized(config))
  await assert.rejects(api.get('/system/time'))
  assert.equal(auth.token, '')
  assert.equal(window.location.hash, '#/login?redirect=%2Fphone')
  assert.equal(sessionStorage.getItem('post_login_redirect'), '/phone')
})

test('failed login does not revoke an existing authenticated session', async () => {
  setActivePinia(createPinia())
  const auth = useAuthStore()
  auth.applyToken('existing-test-session')
  api.defaults.adapter = config => Promise.reject(unauthorized(config))
  await assert.rejects(api.post('/auth/login', {}))
  assert.equal(auth.token, 'existing-test-session')
})
