<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { callCaptionService, type CaptionConfig, type CaptionSnapshot } from '../services/call-captions'
const props = defineProps<{ detailed?: boolean }>()
const form = ref<CaptionConfig | null>(null)
const transcript = ref<CaptionSnapshot>({ rows: [], streams: [], revision: 0 })
const loading = ref(true), saving = ref(false), error = ref(''), saved = ref(false)
const local = ref<{ ready: boolean; message: string } | null>(null)
const follow = ref(true), dialogue = ref<HTMLElement | null>(null)
const names = { local: '本机离线', qwen: '千问', doubao: '豆包' }
const profile = computed(() => form.value?.profiles[form.value.provider])
const streamErrors = computed(() => [...new Set(transcript.value.streams.map(s => s.error).filter(Boolean))])
let alive = true, timer: ReturnType<typeof setTimeout> | undefined, generation = 0
const message = (e: unknown) => {
  const v = e as { response?: { data?: { error?: string } } }
  return v.response?.data?.error || '字幕服务暂时无法访问，请重试'
}
async function checkLocal() {
  try { const result = await callCaptionService.localStatus(); if (alive) local.value = result }
  catch { if (alive) local.value = { ready: false, message: '无法读取本机字幕服务状态' } }
}
async function refresh() {
  const version = ++generation
  try { const config = await callCaptionService.get(); if (alive && version === generation) form.value = config }
  catch (e) { if (alive) error.value = message(e) }
  finally { if (alive) loading.value = false }
}
async function save(clearKeys = false) {
  if (!form.value || saving.value) return
  const previousEnabled = !form.value.enabled
  saving.value = true; saved.value = false; error.value = ''; ++generation
  try {
    const config = await callCaptionService.save(form.value, clearKeys)
    if (alive) { form.value = config; saved.value = true }
  } catch (e) {
    if (alive) { error.value = message(e); if (!props.detailed && form.value) form.value.enabled = previousEnabled }
  } finally { if (alive) saving.value = false }
}
async function poll() {
  if (!alive) return
  try {
    if (!document.hidden && !props.detailed) {
      const value = await callCaptionService.transcript()
      if (alive && value.revision !== transcript.value.revision) {
        transcript.value = value
        if (follow.value) { await nextTick(); if (dialogue.value) dialogue.value.scrollTop = dialogue.value.scrollHeight }
      }
    }
  } catch { /* A temporary poll failure leaves already displayed text in place. */ }
  finally { if (alive) timer = setTimeout(poll, 500) }
}
async function clear() {
  try { transcript.value = await callCaptionService.clear() }
  catch (e) { error.value = message(e) }
}
function translatedLanguage(text: string) { return /[\u4e00-\u9fff]/.test(text) ? '中文译文' : '英文译文' }
function clock(at: string) { return new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) }
onMounted(() => { void refresh(); void checkLocal(); void poll() })
onUnmounted(() => { alive = false; ++generation; if (timer) clearTimeout(timer) })
</script>

<template>
  <section class="ui-card captions-panel" aria-label="实时双语字幕" v-loading="loading">
    <div class="captions-heading">
      <div><h3>实时双语字幕</h3><p>{{ form ? names[form.provider] : '正在读取' }} · 对方 / 我 · 原文与译文对照</p></div>
      <el-switch v-if="form" v-model="form.enabled" aria-label="开启或关闭实时字幕" :disabled="saving || (form.provider === 'local' && !form.enabled && local?.ready === false)" @change="!detailed && save()" />
    </div>
    <p class="caption-note">只显示文字，保留双方通话原声；适用于网页电话及经过 VoHive 的 Groundwire 通话。</p>
    <p class="caption-note">{{ form?.provider === 'local' ? '本机识别和翻译，无需云端密钥。' : '开启后将双方音频发送至所选云端识别服务，文字发送至翻译服务，可能产生费用。' }}识别中的文字会更新，停顿后定稿。字幕仅临时保存在服务内存中，最多200条、保留1小时；刷新网页可重新读取，重启服务或清空后删除。</p>
    <p v-if="error || form?.configuration_error" class="caption-error" role="alert">{{ error || form?.configuration_error }}</p>
    <p v-for="item in streamErrors" :key="item" class="caption-error" role="alert">{{ item }}</p>
    <template v-if="form && detailed">
      <label class="caption-field">字幕服务
        <el-select v-model="form.provider" aria-label="字幕服务提供商"><el-option label="本机离线" value="local" /><el-option label="千问（百炼）" value="qwen" /><el-option label="豆包（火山引擎）" value="doubao" /></el-select>
      </label>
      <p v-if="form.provider === 'local'" class="caption-note" role="status">{{ local?.message || '正在检查本机服务' }} <el-button text @click="checkLocal">检查本机服务</el-button></p>
      <div v-else-if="profile" class="caption-fields">
        <p class="caption-note">识别与翻译分别配置；密钥留空保留已保存值。切换服务后请保存。</p>
        <label class="caption-field">实时语音识别地址<el-input v-model="profile.asr_endpoint" autocomplete="off" /></label>
        <label class="caption-field">识别模型<el-input v-model="profile.asr_model" autocomplete="off" /></label>
        <template v-if="form.provider === 'doubao'">
          <label class="caption-field">语音 App ID（旧版凭据填写，新版 API Key 留空）<el-input v-model="profile.app_id" autocomplete="off" /></label>
          <label class="caption-field">语音 Resource ID<el-input v-model="profile.resource_id" autocomplete="off" /></label>
        </template>
        <label class="caption-field">{{ form.provider === 'doubao' ? '语音 API Key / Access Token' : '百炼 ASR API Key' }}<el-input v-model="profile.asr_key" type="password" autocomplete="new-password" :placeholder="profile.asr_key_configured ? '已配置，留空保留' : '填写识别密钥'" /></label>
        <label class="caption-field">文字翻译地址（完整 chat/completions 地址）<el-input v-model="profile.translation_endpoint" autocomplete="off" /></label>
        <label class="caption-field">翻译模型 / 接入点 ID<el-input v-model="profile.translation_model" autocomplete="off" /></label>
        <label class="caption-field">{{ form.provider === 'doubao' ? '方舟 API Key' : '百炼翻译 API Key（可使用同一个已授权密钥）' }}<el-input v-model="profile.translation_key" type="password" autocomplete="new-password" :placeholder="profile.translation_key_configured ? '已配置，留空保留' : '填写翻译密钥'" /></label>
      </div>
      <div class="caption-actions"><el-button type="primary" :loading="saving" @click="save()">保存字幕设置</el-button><el-button v-if="form.provider !== 'local'" :disabled="saving" @click="save(true)">清除当前服务密钥并关闭</el-button><span v-if="saved" role="status">字幕设置已保存</span></div>
    </template>
    <template v-if="!detailed">
      <div class="caption-toolbar"><router-link to="/settings">配置字幕服务</router-link><label><input v-model="follow" type="checkbox" />跟随最新</label><el-button text @click="clear">清空字幕</el-button></div>
      <div ref="dialogue" class="caption-dialogue" role="log" aria-label="双方双语对话" aria-live="polite" aria-relevant="additions text">
        <p v-if="!transcript.rows.length" class="caption-empty">{{ form?.enabled ? '等待通话语音… 双方说话会分别显示在这里' : '开启实时字幕后，在这里查看双方对话' }}</p>
        <article v-for="row in transcript.rows" :key="row.id" class="caption-bubble" :class="{ mine: row.speaker === 'me' }">
          <div class="caption-meta"><strong>{{ row.speaker === 'me' ? '我' : '对方' }}</strong><time>{{ clock(row.at) }}</time><span>{{ row.final ? '已定稿' : '识别中…' }}</span></div>
          <p class="caption-original"><small>原文</small>{{ row.text }}</p>
          <p v-if="row.translation" class="caption-translated"><small>{{ translatedLanguage(row.translation) }}</small>{{ row.translation }}</p>
          <p v-else class="caption-note">{{ row.final ? '正在翻译…' : '等待更多语音' }}</p>
          <p v-if="row.error" class="caption-error">{{ row.error }}</p>
        </article>
      </div>
      <p class="caption-note">{{ transcript.streams.length ? '字幕连接：' + transcript.streams.map(s => (s.speaker === 'me' ? '我' : '对方') + (s.state === 'listening' ? '识别中' : s.state === 'error' ? '连接异常' : '连接中')).join(' · ') : '通话接通后开始识别；AI 字幕可能有误，请结合原声确认。' }}</p>
    </template>
    <el-button v-if="!form && !loading" @click="refresh">重新读取</el-button>
  </section>
</template>

<style scoped>
.captions-panel{padding:20px;margin:20px 0}.captions-heading{display:flex;align-items:center;justify-content:space-between;gap:16px}.captions-heading h3{margin:0;font-size:18px}.captions-heading p,.caption-note{font-size:12px;color:var(--ui-text-muted);line-height:1.65}.caption-note{margin:12px 0}.caption-field{display:grid;gap:7px;font-size:13px;margin:14px 0;min-width:0}.caption-fields{min-width:0}.caption-actions,.caption-toolbar{display:flex;gap:12px;align-items:center;flex-wrap:wrap;margin:14px 0;font-size:13px}.caption-toolbar{justify-content:space-between}.caption-dialogue{height:360px;overflow-y:auto;overflow-x:hidden;padding:12px;background:var(--ui-bg,#f5f6fb);border-radius:12px;display:flex;flex-direction:column;gap:14px;overscroll-behavior:contain}.caption-empty{margin:auto;color:var(--ui-text-muted);font-size:13px;text-align:center;padding:20px}.caption-bubble{align-self:flex-start;max-width:94%;min-width:55%;padding:12px 14px;background:var(--ui-surface-strong,#fff);color:var(--ui-text,#25223c);border:1px solid var(--ui-border,#e7e8f2);border-radius:4px 14px 14px 14px;overflow-wrap:anywhere}.caption-bubble.mine{align-self:flex-end;background:var(--ui-selected,#f0edff);border-radius:14px 4px 14px 14px}.caption-meta{display:flex;gap:8px;flex-wrap:wrap;font-size:11px;color:var(--ui-text-muted)}.caption-meta strong{color:var(--ui-text,#25223c)}.caption-original,.caption-translated{font-size:14px;line-height:1.65;margin:10px 0 0;white-space:pre-wrap}.caption-translated{color:var(--ui-primary,#4b36b8);border-top:1px solid var(--ui-border,#ddd8f3);padding-top:8px}small{display:block;font-size:10px;color:var(--ui-text-muted);margin-bottom:2px}.caption-error{color:#a32323;background:#fff0f0;padding:9px;border-radius:7px;font-size:12px;overflow-wrap:anywhere}@media(max-width:430px){.captions-panel{padding:14px}.caption-dialogue{height:320px;padding:9px}.caption-bubble{padding:10px;max-width:98%}.caption-heading p{max-width:230px}}
</style>
