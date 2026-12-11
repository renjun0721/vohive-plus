<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { ElMessage, ElMessageBox } from 'element-plus'
import EmptyState from '../components/EmptyState.vue'
import ListSkeleton from '../components/ListSkeleton.vue'
import { Add24Regular, Play24Regular, Stop24Regular, ArrowSync24Regular, Edit24Regular, Delete24Regular, Router24Regular, Link24Regular, Earth24Regular } from '@vicons/fluent'
import type { UpstreamProxyCountry } from '../types/api'
import { upstreamProxyIPv6AddressHint } from '../utils/upstreamProxyAddress'
import ErrorState from '../components/ErrorState.vue'
import PageHeader from '../components/PageHeader.vue'
import { t } from '../i18n'
import ProxyCountryRuleDrawer from '../components/proxy/ProxyCountryRuleDrawer.vue'
import ProxyInstanceEditorDrawer from '../components/proxy/ProxyInstanceEditorDrawer.vue'
import ProxyModeSwitch from '../components/proxy/ProxyModeSwitch.vue'
import ProxyOutboundInventory from '../components/proxy/ProxyOutboundInventory.vue'
import ProxyUpstreamEditorDrawer from '../components/proxy/ProxyUpstreamEditorDrawer.vue'
import ProxyUpstreamInventory from '../components/proxy/ProxyUpstreamInventory.vue'
import { usePollingScheduler } from '../composables/usePollingScheduler'
import { useProxyStore } from '../stores/proxy'
import { useUpstreamProxyStore } from '../stores/upstream-proxy'
import type {
  ProxyDevice,
  ProxyInstance,
  ProxyMode,
  UpstreamProxy,
  UpstreamProxyProbeResponse
} from '../types/api'
import { toAppError } from '../services/http'
import {
  createOutboundProxyPresentation,
  createUpstreamProxyPresentation
} from '../utils/proxyPresentation'
import { createLatestRequestGate } from '../utils/latestRequestGate'
import { upstreamProxyAddressWarning } from '../utils/upstreamProxyAddress'

// ── Tab 控制 ──
const activeTab = ref<'outbound' | 'upstream'>('outbound')

// ══════════════════════════════════════════════════════
// 出站代理（原有逻辑，不动）
// ══════════════════════════════════════════════════════
const proxyStore = useProxyStore()
const { statusMap } = storeToRefs(proxyStore)

const initialLoading = ref(true)
const refreshing = ref(false)
const loadError = ref<{ message: string; status?: number } | null>(null)
const instances = ref<ProxyInstance[]>([])
const devices = ref<ProxyDevice[]>([])
const saving = ref(false)

const drawerOpen = ref(false)
const editingInstance = ref<ProxyInstance | null>(null)
const instanceForm = ref<ProxyInstance>({
  id: '',
  name: '',
  device_id: '',
  enabled: true,
  mode: 'socks5',
  listen_addr: '0.0.0.0',
  listen_port: 1080,
  auth_enabled: false,
  username: '',
  password: ''
})

const modeOptions: Array<{ label: string; value: ProxyMode }> = [
  { label: 'SOCKS5', value: 'socks5' },
  { label: 'HTTP', value: 'http' }
]

const outboundRows = computed(() => instances.value.map(instance => (
  createOutboundProxyPresentation({
    instance,
    status: statusMap.value[instance.id],
    device: devices.value.find(device => device.id === instance.device_id)
  })
)))

watch(
  () => instanceForm.value.auth_enabled,
  (enabled) => {
    if (!enabled) {
      instanceForm.value.username = ''
      instanceForm.value.password = ''
    }
  }
)

async function fetchOverview(opts: { silent?: boolean; initial?: boolean } = {}) {
  const isInitial = opts.initial === true
  const silent = opts.silent === true
  if (isInitial) {
    initialLoading.value = true
  } else if (!silent) {
    refreshing.value = true
  }
  loadError.value = null

  try {
    const result = await proxyStore.fetchOverview()
    if (!result.ok) throw new Error(result.error.message)
    instances.value = proxyStore.instances.map((inst) => ({
      ...inst,
      mode: inst.mode || 'socks5'
    }))
    devices.value = proxyStore.devices
  } catch (e: unknown) {
    const err = toAppError(e)
    loadError.value = {
      message: err.message || '加载代理配置失败',
      status: err.status
    }
  } finally {
    if (isInitial) {
      initialLoading.value = false
    } else if (!silent) {
      refreshing.value = false
    }
  }
}

async function saveConfig() {
  saving.value = true
  try {
    const result = await proxyStore.saveConfig(instances.value)
    if (!result.ok) throw new Error(result.error.message || '保存失败')
    ElMessage.success('配置已保存')
    await fetchOverview()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function startInstance(id: string) {
  try {
    const result = await proxyStore.startInstance(id)
    if (!result.ok) throw new Error(result.error.message || '启动失败')
    ElMessage.success('已启动')
    await fetchOverview()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '启动失败')
  }
}

async function stopInstance(id: string) {
  try {
    const result = await proxyStore.stopInstance(id)
    if (!result.ok) throw new Error(result.error.message || '停止失败')
    ElMessage.success('已停止')
    await fetchOverview()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '停止失败')
  }
}

async function restartInstance(id: string) {
  try {
    const result = await proxyStore.restartInstance(id)
    if (!result.ok) throw new Error(result.error.message || '重启失败')
    ElMessage.success('已重启')
    await fetchOverview()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '重启失败')
  }
}

function resetForm() {
  instanceForm.value = {
    id: '',
    name: '',
    device_id: devices.value[0]?.id || '',
    enabled: true,
    mode: 'socks5',
    listen_addr: '0.0.0.0',
    listen_port: 1080,
    auth_enabled: false,
    username: '',
    password: ''
  }
}

async function openDrawer(inst?: ProxyInstance) {
  if (!inst) {
    editingInstance.value = null
    resetForm()
    instanceForm.value.id = `proxy-${Date.now()}`
    instanceForm.value.listen_port = 10800 + instances.value.length
    drawerOpen.value = true
    return
  }

  try {
    const result = await proxyStore.fetchInstance(inst.id)
    if (!result.ok) throw result.error
    editingInstance.value = inst
    instanceForm.value = { ...result.data, mode: result.data.mode || 'socks5' }
    drawerOpen.value = true
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '读取完整实例配置失败')
  }
}

function saveForm() {
  const form = { ...instanceForm.value }

  if (!form.id) {
    ElMessage.warning('实例 ID 不能为空')
    return
  }
  if (!form.device_id) {
    ElMessage.warning('必须绑定设备')
    return
  }
  if (form.mode !== 'socks5' && form.mode !== 'http') {
    ElMessage.warning('代理模式仅支持 SOCKS5 或 HTTP')
    return
  }
  if (form.listen_port <= 0 || form.listen_port > 65535) {
    ElMessage.warning('监听端口无效')
    return
  }
  if (!form.listen_addr) {
    form.listen_addr = '0.0.0.0'
  }

  if (form.auth_enabled) {
    form.username = (form.username || '').trim()
    form.password = (form.password || '').trim()
    if (!form.username || !form.password) {
      ElMessage.warning('启用认证时必须填写用户名和密码')
      return
    }
  } else {
    form.username = ''
    form.password = ''
  }

  if (editingInstance.value) {
    const idx = instances.value.findIndex((i) => i.id === editingInstance.value!.id)
    if (idx >= 0) {
      instances.value[idx] = form
    }
  } else {
    if (instances.value.some((i) => i.id === form.id)) {
      ElMessage.warning('实例 ID 已存在')
      return
    }
    instances.value.push(form)
  }

  drawerOpen.value = false
  saveConfig()
}

async function deleteInstance(id: string) {
  const confirmed = await ElMessageBox.confirm(
    `确定删除实例 ${id}？`,
    '确认删除',
    { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' }
  ).then(() => true).catch(() => false)

  if (!confirmed) return
  instances.value = instances.value.filter((i) => i.id !== id)
  saveConfig()
}

function editOutboundInstance(id: string) {
  const instance = instances.value.find(item => item.id === id)
  if (instance) void openDrawer(instance)
}

const pollEnabled = computed(() => !initialLoading.value && instances.value.length > 0)
usePollingScheduler(() => fetchOverview({ silent: true }), 5000, {
  enabled: pollEnabled,
  maxIntervalMs: 60000,
  backgroundIntervalMs: 15000
})


// ══════════════════════════════════════════════════════
// 前置代理（新增逻辑）
// ══════════════════════════════════════════════════════
const upstreamStore = useUpstreamProxyStore()
const enabledUpstreamCount = computed(() => upstreamStore.proxies.filter((proxy) => proxy.enabled).length)
const runningOutboundCount = computed(() => outboundRows.value.filter((instance) => instance.running).length)

const upstreamLoading = ref(true)
const upstreamRefreshing = ref(false)
const upstreamError = ref<{ message: string; status?: number } | null>(null)
const upstreamRequestGate = createLatestRequestGate()

// ── 编辑 Drawer ──
const upstreamDrawerOpen = ref(false)
const editingUpstream = ref<UpstreamProxy | null>(null)
const upstreamForm = ref<UpstreamProxy>({
  id: '',
  name: '',
  addr: '',
  username: '',
  password: '',
  enabled: true
})

// ── 国家规则管理 Drawer ──
const countryRuleDrawerOpen = ref(false)
const countryRuleTargetProxy = ref<UpstreamProxy | null>(null)
const selectedCountryCode = ref('')

const availableCountries = computed(() => {
  if (!countryRuleTargetProxy.value) return []
  const bound = new Set(
    upstreamStore.getRulesForProxy(countryRuleTargetProxy.value.id).map((rule) => rule.country_code)
  )
  return upstreamStore.countries.filter((country) => !bound.has(country.country_code))
})

const currentProxyCountryRules = computed(() => {
  if (!countryRuleTargetProxy.value) return []
  return upstreamStore.getRulesForProxy(countryRuleTargetProxy.value.id)
})

// 前置代理列表（带国家规则数量）
const upstreamRows = computed(() => upstreamStore.proxies.map(proxy => (
  createUpstreamProxyPresentation({
    proxy,
    health: upstreamStore.probeStatusMap[proxy.id],
    ruleCount: upstreamStore.getRulesForProxy(proxy.id).length
  })
)))

const countryRuleTargetPresentation = computed(() => {
  const targetId = countryRuleTargetProxy.value?.id
  if (!targetId) return null
  return upstreamRows.value.find(row => row.id === targetId) ?? null
})

async function fetchUpstream(opts: { silent?: boolean; initial?: boolean } = {}) {
  const request = upstreamRequestGate.begin()
  const isInitial = opts.initial === true
  const silent = opts.silent === true
  upstreamLoading.value = isInitial
  upstreamRefreshing.value = !isInitial && !silent
  upstreamError.value = null

  try {
    const result = await upstreamStore.fetchAll()
    if (!request.isCurrent()) return
    const error = result.ok ? upstreamStore.error : result.error
    if (error) throw error
  } catch (e: unknown) {
    if (!request.isCurrent()) return
    const err = toAppError(e)
    upstreamError.value = {
      message: err.message || '加载前置代理失败',
      status: err.status
    }
  } finally {
    if (request.isCurrent()) {
      upstreamLoading.value = false
      upstreamRefreshing.value = false
    }
  }
}

function openUpstreamDrawer(proxy?: UpstreamProxy) {
  if (!proxy) {
    editingUpstream.value = null
    upstreamForm.value = {
      id: '',
      name: '',
      addr: '',
      username: '',
      password: '',
      enabled: true
    }
  } else {
    editingUpstream.value = proxy
    upstreamForm.value = { ...proxy }
    // 密码脱敏时清空，让用户重新输入
    if (upstreamForm.value.password === '****') {
      upstreamForm.value.password = ''
    }
  }
  upstreamDrawerOpen.value = true
}

async function saveUpstreamForm() {
  const form = { ...upstreamForm.value }
  form.id = (form.id || '').trim()
  form.name = (form.name || '').trim()
  form.addr = (form.addr || '').trim()

  if (!form.id) {
    ElMessage.warning('ID 不能为空')
    return
  }
  if (!form.addr) {
    ElMessage.warning('Socks5 地址不能为空')
    return
  }
  const addrWarning = upstreamProxyAddressWarning(form.addr)
  if (addrWarning) {
    ElMessage.warning(addrWarning)
    return
  }

  try {
    if (editingUpstream.value) {
      // 更新
      const result = await upstreamStore.updateProxy(form.id, form)
      if (!result.ok) throw new Error(result.error.message || '更新失败')
      showUpstreamSaveResult(result.data, '前置代理已更新')
    } else {
      // 新增
      const result = await upstreamStore.createProxy(form)
      if (!result.ok) throw new Error(result.error.message || '创建失败')
      showUpstreamSaveResult(result.data, '前置代理已创建')
    }
    upstreamDrawerOpen.value = false
    await fetchUpstream()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '保存失败')
  }
}

function showUpstreamSaveResult(result: UpstreamProxyProbeResponse, fallback: string) {
  const message = result.message?.trim() || fallback
  if (result.status === 'warning') {
    ElMessage.warning(message)
    return
  }
  ElMessage.success(message)
}

async function deleteUpstream(proxy: UpstreamProxy) {
  const confirmed = await ElMessageBox.confirm(
    `确定删除前置代理「${proxy.name || proxy.id}」？\n绑定到该代理的国家规则将自动删除，相关国家会恢复直连。`,
    '确认删除',
    { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' }
  ).then(() => true).catch(() => false)

  if (!confirmed) return

  try {
    const result = await upstreamStore.deleteProxy(proxy.id)
    if (!result.ok) throw new Error(result.error.message || '删除失败')
    ElMessage.success('前置代理已删除')
    await fetchUpstream()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '删除失败')
  }
}

function openCountryRuleDrawer(proxy: UpstreamProxy) {
  countryRuleTargetProxy.value = proxy
  selectedCountryCode.value = ''
  countryRuleDrawerOpen.value = true
}

function findUpstreamProxy(id: string): UpstreamProxy | undefined {
  return upstreamStore.proxies.find(proxy => proxy.id === id)
}

function editUpstreamProxy(id: string) {
  const proxy = findUpstreamProxy(id)
  if (proxy) openUpstreamDrawer(proxy)
}

function removeUpstreamProxy(id: string) {
  const proxy = findUpstreamProxy(id)
  if (proxy) void deleteUpstream(proxy)
}

function manageUpstreamRules(id: string) {
  const proxy = findUpstreamProxy(id)
  if (proxy) openCountryRuleDrawer(proxy)
}

async function doUpsertCountryRule() {
  if (!countryRuleTargetProxy.value || !selectedCountryCode.value) {
    ElMessage.warning('请选择国家')
    return
  }

  try {
    const result = await upstreamStore.upsertCountryRule(selectedCountryCode.value, {
      upstream_proxy_id: countryRuleTargetProxy.value.id,
      enabled: true
    })
    if (!result.ok) throw new Error(result.error.message || '保存规则失败')
    ElMessage.success('国家规则已保存。同一国家绑多条时，开 VoWiFi 会优先选 UDP 正常的节点')
    selectedCountryCode.value = ''
    await fetchUpstream()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '保存规则失败')
  }
}

async function doDeleteCountryRule(countryCode: string) {
  try {
    const result = await upstreamStore.deleteCountryRule(countryCode, countryRuleTargetProxy.value?.id || '')
    if (!result.ok) throw new Error(result.error.message || '删除规则失败')
    ElMessage.success('已从该代理移除这个国家')
    await fetchUpstream()
  } catch (e: unknown) {
    const err = toAppError(e)
    ElMessage.error(err.message || '删除规则失败')
  }
}

// ── 统一初始化 ──
onMounted(() => {
  fetchOverview({ initial: true })
  fetchUpstream({ initial: true })
})

// 前置代理轮询
const upPollEnabled = computed(() => !upstreamLoading.value && activeTab.value === 'upstream')
usePollingScheduler(() => fetchUpstream({ silent: true }), 10000, {
  enabled: upPollEnabled,
  maxIntervalMs: 60000,
  backgroundIntervalMs: 30000
})

const instancesWithStatus = computed(() => instances.value.map(inst => ({ ...inst, status: statusMap.value[inst.id] || { id: inst.id, running: false } })))
const upstreamProxiesWithRuleCount = computed(() => upstreamStore.proxies.map(proxy => ({ ...proxy, ruleCount: upstreamStore.getRulesForProxy(proxy.id).length })))
function formatModeLabel(mode: string | undefined) { return mode === 'http' ? 'HTTP' : 'SOCKS5' }
function formatCountryLabel(country: UpstreamProxyCountry) { return `${country.country_code} · ${country.country_name || country.country_code}${country.mccs?.length ? ' · MCC ' + country.mccs.join('/') : ''}` }
</script>

<template>
  <div class="max-w-7xl mx-auto">
    <PageHeader title="代理管理" subtitle="管理蜂窝流量出口和 Wi-Fi Calling 的漫游连接" />
    <div class="next-proxy-toolbar">
      <nav class="next-segments" aria-label="代理类型">
        <button :class="{active:activeTab==='outbound'}" :aria-current="activeTab==='outbound'?'page':undefined" @click="activeTab='outbound'">本地出站代理</button>
        <button :class="{active:activeTab==='upstream'}" :aria-current="activeTab==='upstream'?'page':undefined" @click="activeTab='upstream'">漫游前置代理</button>
      </nav>
      <div class="flex gap-2"><el-button @click="activeTab==='upstream'?fetchUpstream():fetchOverview()" :loading="refreshing||upstreamRefreshing">刷新</el-button><el-button type="primary" @click="activeTab==='upstream'?openUpstreamDrawer():openDrawer()">新增代理</el-button></div>
    </div>
    <p class="next-proxy-description">{{activeTab==='upstream'?'让 SIM 的 Wi-Fi Calling 通过指定节点连接运营商。按 SIM 归属国家匹配，未配置国家规则时直连。':'让其他应用通过模组的蜂窝网络上网。每个实例需要绑定一台设备，不用于导入海外 VPS 节点。'}}</p>
    <section v-if="activeTab==='upstream'" aria-label="漫游前置代理">
      <ErrorState v-if="upstreamError" title="加载前置代理失败" :message="upstreamError.message" @retry="fetchUpstream()" />
      <ListSkeleton v-else-if="upstreamLoading&&upstreamRows.length===0" :rows="2" />
      <EmptyState v-else-if="upstreamRows.length===0" title="暂无漫游前置代理" subtitle="新增支持 SOCKS5 UDP 的节点，然后配置 SIM 归属国家规则" />
      <article v-for="proxy in upstreamRows" :key="proxy.id" class="next-proxy-card">
        <header><h2>{{proxy.name}}<el-tag :type="proxy.enabled?'success':'info'">{{proxy.enabledLabel}}</el-tag><el-tag type="info">SOCKS5</el-tag></h2><div class="flex gap-2"><el-button size="small" @click="editUpstreamProxy(proxy.id)">编辑</el-button><el-button size="small" type="danger" plain @click="removeUpstreamProxy(proxy.id)">删除</el-button></div></header>
        <p>代理地址 <code>{{proxy.address}}</code> · {{proxy.authenticationLabel}}</p>
        <p :title="proxy.healthDetail">公共 DNS UDP 检测：{{proxy.healthLabel}}。实际 VoWiFi 连接以 ePDG / IMS 状态为准。</p>
        <section class="next-rule-summary"><header><strong>国家规则</strong><span class="text-sm text-gray-500">按 SIM 归属 MCC 匹配</span></header><div class="next-rule-list"><div><p v-if="proxy.ruleCount===0"><strong>暂无国家规则</strong><br>添加国家后，该国 SIM 才会匹配此代理。</p><div v-else class="flex gap-2 flex-wrap"><el-tag v-for="rule in upstreamStore.getRulesForProxy(proxy.id)" :key="rule.country_code" :type="rule.enabled?'success':'info'">{{rule.country_code}}{{rule.enabled?'':' · 停用'}}</el-tag></div></div><el-button @click="manageUpstreamRules(proxy.id)">管理国家规则</el-button></div></section>
      </article>
    </section>
    <section v-else aria-label="本地出站代理">
      <ErrorState v-if="loadError" title="加载本地代理失败" :message="loadError.message" @retry="fetchOverview()" />
      <ListSkeleton v-else-if="initialLoading&&outboundRows.length===0" :rows="2" />
      <EmptyState v-else-if="outboundRows.length===0" title="暂无本地出站代理" subtitle="创建一个实例并绑定有蜂窝网络的模组，获得 SOCKS5 或 HTTP 出口" />
      <article v-for="proxy in outboundRows" :key="proxy.id" class="next-proxy-card"><header><h2>{{proxy.name}}<el-tag :type="proxy.running?'success':'info'">{{proxy.runningLabel}}</el-tag><el-tag type="info">{{proxy.modeLabel}}</el-tag></h2><div class="flex gap-2 flex-wrap"><el-button size="small" @click="proxy.running?stopInstance(proxy.id):startInstance(proxy.id)">{{proxy.running?'停止':'启动'}}</el-button><el-button size="small" @click="restartInstance(proxy.id)">重启</el-button><el-button size="small" @click="openDrawer(instances.find(item=>item.id===proxy.id))">编辑</el-button><el-button size="small" type="danger" plain @click="deleteInstance(proxy.id)">删除</el-button></div></header><p>监听地址 <code>{{proxy.endpoint}}</code> · {{proxy.authenticationLabel}} · {{proxy.enabledLabel}}</p><div class="next-rule-list"><strong>出口设备：{{proxy.deviceLabel}}</strong><p v-if="proxy.lastError" role="alert">{{proxy.lastError}}</p></div></article>
    </section>
    <el-drawer v-model="drawerOpen" :title="editingInstance ? '编辑代理实例' : '新增代理实例'" size="560px">
      <div class="space-y-6 pb-6">
        <div class="space-y-4">
          <div class="flex items-center gap-2 pb-2 border-b border-gray-100 dark:border-gray-800">
            <div class="w-1 h-4 bg-indigo-500 rounded-full"></div>
            <h3 class="text-sm font-bold text-gray-900 dark:text-gray-100">基础设置</h3>
          </div>

          <div class="grid grid-cols-2 gap-4">
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">实例 ID</label>
              <el-input v-model="instanceForm.id" :disabled="!!editingInstance" placeholder="唯一标识" />
            </div>
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">名称</label>
              <el-input v-model="instanceForm.name" placeholder="显示名称" />
            </div>
          </div>

          <div class="space-y-1">
            <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">绑定设备（必填）</label>
            <el-select v-model="instanceForm.device_id" placeholder="选择设备" class="w-full">
              <el-option v-for="d in devices" :key="d.id" :label="`${d.name} (${d.interface})`" :value="d.id" />
            </el-select>
          </div>

          <div class="space-y-1">
            <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">代理模式</label>
            <el-select v-model="instanceForm.mode" placeholder="选择代理模式" class="w-full">
              <el-option
                v-for="opt in modeOptions"
                :key="opt.value"
                :label="opt.label"
                :value="opt.value"
              />
            </el-select>
          </div>

          <div class="grid grid-cols-2 gap-4">
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">监听地址</label>
              <el-input v-model="instanceForm.listen_addr" placeholder="0.0.0.0" />
            </div>
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">监听端口</label>
              <el-input-number v-model="instanceForm.listen_port" :min="1" :max="65535" class="!w-full" />
            </div>
          </div>

          <div class="ui-panel-muted p-3 flex items-center justify-between rounded-lg">
            <div>
              <div class="text-sm font-bold text-gray-800 dark:text-gray-100">启用实例</div>
              <div class="text-xs text-gray-500">禁用后实例不会自动启动</div>
            </div>
            <el-switch v-model="instanceForm.enabled" />
          </div>
        </div>

        <div class="space-y-4">
          <div class="flex items-center gap-2 pb-2 border-b border-gray-100 dark:border-gray-800">
            <div class="w-1 h-4 bg-amber-500 rounded-full"></div>
            <h3 class="text-sm font-bold text-gray-900 dark:text-gray-100">认证设置</h3>
          </div>

          <div class="ui-panel-muted p-3 flex items-center justify-between rounded-lg">
            <div>
              <div class="text-sm font-bold text-gray-800 dark:text-gray-100">启用账号认证</div>
              <div class="text-xs text-gray-500">关闭后将允许免认证连接</div>
            </div>
            <el-switch v-model="instanceForm.auth_enabled" />
          </div>

          <div v-if="instanceForm.auth_enabled" class="grid grid-cols-2 gap-4">
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">用户名</label>
              <el-input v-model="instanceForm.username" placeholder="例如 user01" />
            </div>
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">密码</label>
              <el-input v-model="instanceForm.password" type="password" show-password placeholder="请输入密码" />
            </div>
          </div>
        </div>
      </div>

      <template #footer>
        <div class="flex items-center justify-end gap-2">
          <el-button @click="drawerOpen = false">取消</el-button>
          <el-button type="primary" @click="saveForm">保存</el-button>
        </div>
      </template>
    </el-drawer>

    <!-- ═══════════ 前置代理编辑 Drawer ═══════════ -->
    <el-drawer v-model="upstreamDrawerOpen" :title="editingUpstream ? '编辑前置代理' : '新增前置代理'" size="520px">
      <div class="space-y-6 pb-6">
        <div class="space-y-4">
          <div class="flex items-center gap-2 pb-2 border-b border-gray-100 dark:border-gray-800">
            <div class="w-1 h-4 bg-violet-500 rounded-full"></div>
            <h3 class="text-sm font-bold text-gray-900 dark:text-gray-100">代理信息</h3>
          </div>

          <div class="grid grid-cols-2 gap-4">
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">代理 ID</label>
              <el-input v-model="upstreamForm.id" :disabled="!!editingUpstream" placeholder="唯一标识，如 jp-proxy-01" />
            </div>
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">名称</label>
              <el-input v-model="upstreamForm.name" placeholder="例如：日本代理" />
            </div>
          </div>

          <div class="space-y-1">
            <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">Socks5 地址</label>
            <el-input v-model="upstreamForm.addr" placeholder="host:port，例如 1.2.3.4:1080 或 [2001:db8::1]:1080" />
            <div class="text-xs text-gray-400 mt-1">VoWiFi 通过此 Socks5 代理连接运营商，实现跨区域本地 VoWiFi。{{ upstreamProxyIPv6AddressHint }}。保存时会自动探测 Socks5 握手与 UDP Associate。</div>
          </div>

          <div class="ui-panel-muted p-3 flex items-center justify-between rounded-lg">
            <div>
              <div class="text-sm font-bold text-gray-800 dark:text-gray-100">启用代理</div>
              <div class="text-xs text-gray-500">禁用后绑定到该代理的国家规则会回退为直连</div>
            </div>
            <el-switch v-model="upstreamForm.enabled" />
          </div>
        </div>

        <div class="space-y-4">
          <div class="flex items-center gap-2 pb-2 border-b border-gray-100 dark:border-gray-800">
            <div class="w-1 h-4 bg-amber-500 rounded-full"></div>
            <h3 class="text-sm font-bold text-gray-900 dark:text-gray-100">鉴权设置（可选）</h3>
          </div>

          <div class="grid grid-cols-2 gap-4">
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">用户名</label>
              <el-input v-model="upstreamForm.username" placeholder="留空则免鉴权" />
            </div>
            <div class="space-y-1">
              <label class="text-xs font-bold text-gray-500 uppercase tracking-wider">密码</label>
              <el-input v-model="upstreamForm.password" type="password" show-password placeholder="留空则免鉴权" />
              <div class="text-xs text-gray-400 mt-1">编辑已有代理时留空会保持原密码不变。</div>
            </div>
          </div>
        </div>
      </div>

      <template #footer>
        <div class="flex items-center justify-end gap-2">
          <el-button @click="upstreamDrawerOpen = false">取消</el-button>
          <el-button type="primary" @click="saveUpstreamForm">
            {{ editingUpstream ? '更新' : '创建' }}
          </el-button>
        </div>
      </template>
    </el-drawer>

    <!-- ═══════════ 国家规则 Drawer ═══════════ -->
    <el-drawer v-model="countryRuleDrawerOpen" :title="`国家规则 — ${countryRuleTargetProxy?.name || countryRuleTargetProxy?.id || ''}`" size="min(560px, 100vw)" class="country-rule-drawer" append-to-body>
      <div class="space-y-6 pb-6">
        <!-- 已配置国家规则 -->
        <div class="space-y-4">
          <div class="flex items-center gap-2 pb-2 border-b border-gray-100 dark:border-gray-800">
            <div class="w-1 h-4 bg-green-500 rounded-full"></div>
            <h3 class="text-sm font-bold text-gray-900 dark:text-gray-100">已路由到该代理的国家</h3>
          </div>

          <EmptyState
            v-if="currentProxyCountryRules.length === 0"
            title="暂无国家规则"
            subtitle="未配置的国家会默认直连"
          />

          <div v-else class="space-y-2">
            <div
              v-for="rule in currentProxyCountryRules"
              :key="rule.country_code"
              class="ui-panel-muted p-3 flex items-center justify-between rounded-lg"
            >
              <div class="flex items-center gap-2 min-w-0">
                <span class="w-2 h-2 rounded-full bg-green-500 shrink-0"></span>
                <div class="min-w-0">
                  <div class="text-sm font-medium text-gray-900 dark:text-white truncate">
                    {{ rule.country_code }} · {{ rule.country_name || rule.country_code }}
                  </div>
                  <div class="text-xs text-gray-400 font-mono truncate">MCC {{ rule.mccs.join('/') || '-' }}</div>
                </div>
              </div>
              <el-button size="small" type="danger" text @click="doDeleteCountryRule(rule.country_code)">
                删除规则
              </el-button>
            </div>
          </div>
        </div>

        <!-- 添加国家规则 -->
        <div class="space-y-4">
          <div class="flex items-center gap-2 pb-2 border-b border-gray-100 dark:border-gray-800">
            <div class="w-1 h-4 bg-blue-500 rounded-full"></div>
            <h3 class="text-sm font-bold text-gray-900 dark:text-gray-100">添加国家规则</h3>
          </div>

          <div class="country-rule-composer">
            <el-select v-model="selectedCountryCode" placeholder="选择国家" class="country-rule-select" popper-class="country-rule-options" filterable>
              <el-option
                v-for="country in availableCountries"
                :key="country.country_code"
                :label="formatCountryLabel(country)"
                :value="country.country_code"
              >
                <div class="country-rule-option">
                  <span>{{ country.country_code }} · {{ country.country_name || country.country_code }}</span>
                  <el-tag
                    v-if="upstreamStore.getRuleForCountry(country.country_code)?.upstream_proxy_id === countryRuleTargetProxy?.id"
                    size="small"
                    type="success"
                    class="ml-2"
                  >
                    已配置
                  </el-tag>
                  <span class="text-xs text-gray-400 font-mono ml-2">MCC {{ country.mccs.join('/') }}</span>
                </div>
              </el-option>
            </el-select>
            <el-button type="primary" @click="doUpsertCountryRule" :disabled="!selectedCountryCode">
              <el-icon class="mr-1.5"><Link24Regular /></el-icon>
              <span>保存规则</span>
            </el-button>
          </div>

          <el-alert type="info" :closable="false" show-icon class="!py-2">
            <template #default>
              <span class="text-xs">规则按 SIM 归属 MCC 解析国家。例如 US 会覆盖 MCC 310/311/312/313/314/315/316 等表内分组；没有配置规则的国家默认直连。需要重启 VoWiFi 生效。</span>
            </template>
          </el-alert>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.proxy-tabs :deep(.el-tabs__header) {
  margin-bottom: 0;
}
.proxy-tabs :deep(.el-tabs__nav-wrap::after) {
  height: 1px;
}
</style>
