<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessageBox } from 'element-plus'
import { Board24Regular, Phone24Regular, Mail24Regular, Dialpad24Regular, CalendarClock24Regular, Settings24Regular, Globe24Regular, DocumentText24Regular, Chat24Regular, SignOut24Regular } from '@vicons/fluent'
import PhoneCallBar from '../components/PhoneCallBar.vue'
import SmsNotificationCenter from '../components/sms/SmsNotificationCenter.vue'
import SwitchDark from '../components/SwitchDark.vue'
import ErrorBoundary from '../components/ErrorBoundary.vue'
import LoadingScreen from '../components/LoadingScreen.vue'
import { useAuthStore } from '../stores/auth'
import { usePhoneStore } from '../stores/phone'
import { useDevicesStore } from '../stores/devices'
import { usePollingScheduler } from '../composables/usePollingScheduler'
import { debugCollector } from '../debug/collector'

defineProps<{ isDark: boolean }>()
const emit = defineEmits<{ 'toggle-theme': [event: boolean] }>()
const router = useRouter()
const route = useRoute()
const auth = useAuthStore()
const phone = usePhoneStore()
const devices = useDevicesStore()
const debugOpen = ref(false)
const DebugPanel = defineAsyncComponent(() => import('../components/DebugPanel.vue'))
const primary = [
  { path: '/devices', label: '设备', icon: Phone24Regular },
  { path: '/sms', label: '短信', icon: Mail24Regular },
  { path: '/phone', label: '通话', icon: Dialpad24Regular },
  { path: '/automatic-tasks', label: '自动化', icon: CalendarClock24Regular },
  { path: '/settings', label: '设置', icon: Settings24Regular }
]
const settings = [
  { path: '/settings', label: '通用与通知', icon: Settings24Regular },
  { path: '/proxy', label: '代理管理', icon: Globe24Regular },
  { path: '/logs', label: '系统日志', icon: DocumentText24Regular },
  { path: '/commands', label: '指令与余额', icon: Chat24Regular },
  { path: '/', label: '运行概览', icon: Board24Regular }
]
const inSettings = computed(() => settings.some(item => item.path === route.path))
const onlineCount = computed(() => devices.list.filter(device => device.control_online ?? device.healthy).length)
const deviceSummary = computed(() => devices.error ? '设备状态暂不可用' : devices.lastOkAt === null ? '正在读取设备' : `${onlineCount.value} 台在线`)
usePollingScheduler(async () => { await devices.fetchList() }, 15000, { backgroundIntervalMs: 60000 })
async function logout() {
  const confirmed = await ElMessageBox.confirm('确认退出登录？', '退出登录', { confirmButtonText: '退出', cancelButtonText: '取消' }).then(() => true).catch(() => false)
  if (confirmed) { auth.logout(); await router.push('/login') }
}
function onKeydown(event: KeyboardEvent) {
  if (event.ctrlKey && event.shiftKey && event.key.toLowerCase() === 'd') { event.preventDefault(); debugOpen.value = !debugOpen.value }
}
onMounted(() => { void phone.initialize(); void devices.fetchList(); window.addEventListener('keydown', onKeydown) })
onUnmounted(() => { phone.dispose(); window.removeEventListener('keydown', onKeydown) })
watch(() => debugCollector.openPanelRequestAt.value, () => { debugOpen.value = true })
</script>
<template>
  <div v-if="auth.isAuthenticated" class="next-console">
    <header class="next-topbar">
      <router-link to="/devices" class="next-brand" aria-label="VoHive Plus 设备管理"><span class="next-brand-mark" aria-hidden="true">V</span><strong>VoHive <small>Plus</small></strong></router-link>
      <div class="next-topbar-actions">
        <router-link to="/devices" class="next-online" :class="{ 'is-unknown': devices.error || devices.lastOkAt === null }"><span aria-hidden="true"></span>{{ deviceSummary }}</router-link>
        <SmsNotificationCenter />
        <SwitchDark :is-dark="isDark" @toggle="event => emit('toggle-theme', event)" />
        <el-button text circle aria-label="退出登录" @click="logout"><el-icon><SignOut24Regular /></el-icon></el-button>
      </div>
    </header>
    <main id="main-content" class="next-main">
      <nav v-if="inSettings" class="next-settings-nav" aria-label="系统设置分类">
        <router-link v-for="item in settings" :key="item.path" :to="item.path" :class="{ active: route.path === item.path }" :aria-current="route.path === item.path ? 'page' : undefined"><el-icon><component :is="item.icon" /></el-icon>{{ item.label }}</router-link>
      </nav>
      <router-view v-slot="{ Component }">
        <ErrorBoundary v-if="Component" title="页面渲染失败"><component :is="Component" /></ErrorBoundary>
        <LoadingScreen v-else title="正在加载页面…" subtitle="正在准备页面组件与资源" />
      </router-view>
    </main>
    <nav class="next-dock" aria-label="主导航">
      <router-link v-for="item in primary" :key="item.path" :to="item.path" :class="{ active: item.path === '/settings' ? inSettings : route.path === item.path }" :aria-current="(item.path === '/settings' ? inSettings : route.path === item.path) ? 'page' : undefined"><el-icon><component :is="item.icon" /></el-icon><span>{{ item.label }}</span></router-link>
    </nav>
    <PhoneCallBar /><DebugPanel v-model="debugOpen" />
  </div>
</template>
