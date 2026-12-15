import { api } from '../stores/auth'

export const LOCAL_TRANSLATION_ENDPOINT = 'ws://127.0.0.1:18778/v1/realtime/translations'
export const LOCAL_TRANSLATION_MODEL = 'vohive-local-opus-mt'

export type TranslationConfig = {
  enabled: boolean
  incoming: boolean
  outgoing: boolean
  endpoint: string
  model: string
  max_minutes: number
}
export type TranslationStatus = { state: 'off' | 'connecting' | 'translating' | 'error'; error?: string }
export type TranslationSettings = TranslationConfig & {
  key_configured: boolean
  configuration_error?: string
  sessions: { media_id: string; incoming: TranslationStatus; outgoing: TranslationStatus }[]
}
export const callTranslationService = {
  async localStatus(): Promise<{ ready: boolean; message: string }> {
    return (await api.get('/phone/translation/local')).data
  },
  async get(): Promise<TranslationSettings> {
    return (await api.get<TranslationSettings>('/phone/translation')).data
  },
  async save(config: TranslationConfig, apiKey?: string, clearKey = false): Promise<TranslationSettings> {
    return (await api.put<TranslationSettings>('/phone/translation', {
      ...config,
      ...(apiKey?.trim() ? { api_key: apiKey.trim() } : {}),
      ...(clearKey ? { clear_api_key: true } : {})
    })).data
  }
}
