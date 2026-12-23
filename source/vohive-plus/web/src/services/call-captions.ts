import { api } from '../stores/auth'
export type CaptionProfile = {
  asr_endpoint: string; asr_model: string; translation_endpoint: string; translation_model: string
  app_id?: string; resource_id?: string; asr_key?: string; translation_key?: string
  asr_key_configured?: boolean; translation_key_configured?: boolean
}
export type CaptionConfig = { enabled: boolean; provider: 'local' | 'qwen' | 'doubao'; profiles: Record<string, CaptionProfile>; configuration_error?: string }
export type CaptionRow = { id: string; media_id: string; speaker: 'me' | 'remote'; text: string; translation: string; final: boolean; error?: string; at: string; revision: number }
export type CaptionSnapshot = { rows: CaptionRow[]; streams: { media_id: string; speaker: string; state: string; error?: string }[]; revision: number }
export const callCaptionService = {
  async get(): Promise<CaptionConfig> { return (await api.get('/phone/captions')).data },
  async save(config: CaptionConfig, clearKeys = false): Promise<CaptionConfig> { return (await api.put('/phone/captions', { ...config, clear_keys: clearKeys })).data },
  async transcript(): Promise<CaptionSnapshot> { return (await api.get('/phone/captions/transcript')).data },
  async clear(): Promise<CaptionSnapshot> { return (await api.delete('/phone/captions/transcript')).data },
  async localStatus(): Promise<{ ready: boolean; message: string }> { return (await api.get('/phone/captions/local')).data }
}
