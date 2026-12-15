<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { callTranslationService, LOCAL_TRANSLATION_ENDPOINT, LOCAL_TRANSLATION_MODEL, type TranslationConfig, type TranslationSettings } from '../services/call-translation'

const props = withDefaults(defineProps<{ detailed?: boolean }>(), { detailed: false })
const settings = ref<TranslationSettings | null>(null)
const form = ref<TranslationConfig | null>(null)
const apiKey = ref('')
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const localStatus = ref<{ ready: boolean; message: string } | null>(null)
const checkingLocal = ref(false)
const localMode = computed(() => form.value?.endpoint === LOCAL_TRANSLATION_ENDPOINT && form.value?.model === LOCAL_TRANSLATION_MODEL)
const activeLocalMode = computed(() => settings.value?.endpoint === LOCAL_TRANSLATION_ENDPOINT && settings.value?.model === LOCAL_TRANSLATION_MODEL)
let timer: ReturnType<typeof setInterval> | undefined
let alive = true
let revision = 0
let refreshing = false
const statusLabels: Record<string, string> = { off: '关闭', connecting: '连接中', translating: '翻译中', error: '已中断' }
const streamStates = computed(() => (settings.value?.sessions || []).flatMap(s => [s.incoming, s.outgoing]).filter(s => s.state !== 'off'))
const streamError = computed(() => streamStates.value.find(s => s.error)?.error || '')
const summary = computed(() => {
  if (!settings.value?.enabled) return '已关闭 · 使用原声'
  if (streamError.value) return '翻译已中断'
  if (streamStates.value.some(s => s.state === 'connecting')) return '正在连接翻译服务'
  if (streamStates.value.some(s => s.state === 'translating')) return '翻译中 · AI 合成语音'
  return '已开启 · 等待通话'
})
function configOf(value: TranslationSettings): TranslationConfig {
  return { enabled: value.enabled, incoming: value.incoming, outgoing: value.outgoing, endpoint: value.endpoint, model: value.model, max_minutes: value.max_minutes }
}
function message(e: unknown, fallback: string): string {
  const value = e as { response?: { data?: { error?: string } } }
  return value.response?.data?.error || fallback
}
async function checkLocal() {
  checkingLocal.value = true
  try {
    const result = await callTranslationService.localStatus()
    if (alive) localStatus.value = result
  } catch { if (alive) localStatus.value = { ready: false, message: '本机离线服务状态读取失败' } }
  finally { if (alive) checkingLocal.value = false }
}
function selectBackend(local: boolean) {
  if (!form.value) return
  form.value.enabled = false
  apiKey.value = ''
  form.value.endpoint = local ? LOCAL_TRANSLATION_ENDPOINT : 'wss://api.openai.com/v1/realtime/translations'
  form.value.model = local ? LOCAL_TRANSLATION_MODEL : 'gpt-realtime-translate'
  if (local) void checkLocal()
}
async function refresh(initial = false) {
  if (saving.value || refreshing) return
  refreshing = true
  const requestRevision = revision
  if (initial) loading.value = true
  try {
    const result = await callTranslationService.get()
    if (!alive || saving.value || requestRevision !== revision) return
    settings.value = result
    if (initial || !props.detailed) form.value = configOf(result)
    if (initial && props.detailed && localMode.value) void checkLocal()
    error.value = ''
  } catch (e) { if (initial && alive) error.value = message(e, '读取翻译设置失败') }
  finally { refreshing = false; if (alive) loading.value = false }
}
async function save(clearKey = false) {
  if (!form.value || saving.value) return
  saving.value = true
  revision++
  error.value = ''
  try {
    const result = await callTranslationService.save(form.value, apiKey.value, clearKey)
    if (!alive) return
    settings.value = result
    form.value = configOf(result)
    apiKey.value = ''
    if (props.detailed) ElMessage.success('翻译设置已保存')
  } catch (e) {
    if (!alive) return
    error.value = message(e, '保存翻译设置失败')
    if (settings.value && !props.detailed) form.value = configOf(settings.value)
  } finally { if (alive) saving.value = false }
}
onMounted(() => { void refresh(true); timer = setInterval(() => { void refresh() }, 2500) })
onUnmounted(() => { alive = false; if (timer) clearInterval(timer); apiKey.value = '' })
</script>

<template>
  <section class="ui-card translation-panel" aria-label="AI 通话翻译" v-loading="loading">
    <div class="translation-heading">
      <div>
        <h3>AI 中英通话翻译</h3>
        <p>{{ summary }} · 适用于网页电话和 Groundwire</p>
      </div>
      <el-switch v-if="form" v-model="form.enabled" :disabled="saving || (detailed && localMode && !form.enabled && localStatus?.ready === false)" aria-label="开启或关闭 AI 通话翻译" @change="!detailed && save()" />
    </div>
    <p class="translation-notice">{{ activeLocalMode ? '本机离线模式在设备上识别、翻译和播报，不调用云端翻译。' : '开启后会将所选方向的音频发送给配置的 AI 服务，可能产生费用。' }}请告知对方正在使用 AI 译音。开关和方向设置会应用到当前及后续通话。</p>
    <div v-if="error || streamError || settings?.configuration_error" class="translation-error" role="alert">{{ error || streamError || settings?.configuration_error }}。关闭翻译可恢复原声。</div>
    <template v-if="form">
      <div class="translation-directions">
        <label><span>对方说英文 → 我听中文</span><el-switch v-model="form.incoming" :disabled="saving" aria-label="对方英文翻译成中文" @change="!detailed && save()" /></label>
        <label><span>我说中文 → 对方听英文</span><el-switch v-model="form.outgoing" :disabled="saving" aria-label="我的中文翻译成英文" @change="!detailed && save()" /></label>
      </div>
      <p class="translation-notice">翻译需要一定等待时间；开启的方向只播放译音。服务中断时该方向暂停发声，关闭翻译即可恢复原声。</p>
      <div v-if="detailed" class="translation-fields">
        <div class="translation-actions" aria-label="翻译处理方式">
          <el-button :type="!localMode ? 'primary' : 'default'" :disabled="saving" @click="selectBackend(false)">云端 API</el-button>
          <el-button :type="localMode ? 'primary' : 'default'" :disabled="saving" @click="selectBackend(true)">本机离线</el-button>
        </div>
        <template v-if="localMode">
          <p class="translation-notice">本机使用SenseVoice 分段识别、OPUS-MT 和 Matcha 播报，无需云端密钥。按短句翻译，连续长句会分段；使用前请先确认本机服务就绪。</p>
          <p class="translation-notice" role="status">{{ localStatus?.message || '尚未检查本机服务' }} <el-button text :loading="checkingLocal" @click="checkLocal()">检查本机服务</el-button></p>
        </template>
        <p v-else class="translation-notice">支持 OpenAI 实时语音翻译及兼容同一协议的服务。普通聊天 API 地址不能直接用于语音翻译。</p>
        <label>实时翻译 WebSocket 地址<el-input v-model="form.endpoint" placeholder="wss://api.openai.com/v1/realtime/translations" autocomplete="off" /></label>
        <label>模型名称<el-input v-model="form.model" placeholder="gpt-realtime-translate" autocomplete="off" /></label>
        <label v-if="!localMode">API 密钥<el-input v-model="apiKey" type="password" show-password autocomplete="new-password" :placeholder="settings?.key_configured ? '已配置，留空保留原密钥' : '填写服务商提供的 API 密钥'" /></label>
        <label>单次翻译最长时长（分钟）<el-input-number v-model="form.max_minutes" :min="1" :max="60" /></label>
        <p class="translation-notice">{{ localMode ? '已有云端密钥会保留，不发送给本机模型。' : '密钥仅保存在服务器，不会回传到网页。' }}修改并保存设置会重新建立正在使用的翻译连接。选择处理方式后，请检查开关并保存。</p>
        <div class="translation-actions">
          <el-button type="primary" :loading="saving" @click="save()">保存翻译设置</el-button>
          <el-button v-if="settings?.key_configured" :disabled="saving" @click="save(true)">清除密钥并关闭</el-button>
        </div>
      </div>
      <router-link v-else to="/settings" class="translation-config-link">配置翻译服务和密钥</router-link>
      <p v-if="streamStates.length" class="translation-notice">当前连接：{{ streamStates.map(s => statusLabels[s.state] || s.state).join(' / ') }}</p>
    </template>
    <el-button v-else :disabled="loading" @click="refresh(true)">重新读取</el-button>
  </section>
</template>

<style scoped>
.translation-panel { padding: 20px; margin: 20px 0; }
.translation-heading { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.translation-heading h3 { font-size: 17px; font-weight: 700; margin: 0 0 4px; }
.translation-heading p, .translation-notice { font-size: 13px; color: var(--ui-text-muted); line-height: 1.65; }
.translation-notice { margin: 12px 0; }
.translation-directions { display: grid; gap: 12px; margin: 16px 0; }
.translation-directions label { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-size: 14px; }
.translation-error { color: #b42318; background: #fff1f0; border-radius: 8px; padding: 10px; margin: 12px 0; font-size: 13px; }
.translation-fields { display: grid; gap: 14px; margin-top: 18px; }
.translation-fields label { display: grid; gap: 7px; font-size: 14px; }
.translation-actions { display: flex; flex-wrap: wrap; gap: 10px; }
.translation-config-link { font-size: 13px; color: var(--el-color-primary); }
@media (max-width: 430px) { .translation-panel { padding: 14px; } .translation-heading p { max-width: 230px; } }
</style>
