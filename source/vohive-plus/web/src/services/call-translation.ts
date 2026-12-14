import { api } from '../stores/auth'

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
