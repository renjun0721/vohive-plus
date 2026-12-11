<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api } from '../stores/auth'
import { toAppError } from '../services/http'
import { usePollingScheduler } from '../composables/usePollingScheduler'
import AutomaticTasks from './AutomaticTasks.vue'
import PageHeader from '../components/PageHeader.vue'
import { automationService } from '../services/automation'
import type { AutomaticTask } from '../types/automation'

type Step = { kind: 'notify' | 'delay' | 'task'; text?: string; seconds?: number; task_id?: number }
type Definition = { name: string; enabled: boolean; trigger: { kind: 'manual' | 'sms_received' | 'interval'; interval_seconds?: number; device_id?: string; contains?: string }; steps: Step[] }
type Flow = { id: number; definition: Definition }
type Run = { id: number; flow_id: number; status: string; error?: string; created_at: string; results: {kind: string; status: string; error?: string}[] }
const workspace = ref<'workflows'|'tasks'>('workflows')
const flows = ref<Flow[]>([])
const runs = ref<Run[]>([])
const tasks = ref<AutomaticTask[]>([])
const loading = ref(true)
const error = ref('')
const editor = ref(false)
const saving = ref(false)
const editingID = ref<number|null>(null)
const busy = ref<number|null>(null)
const statusLabels: Record<string,string> = {queued:'等待执行',running:'执行中',success:'已完成',failed:'失败',interrupted:'已中断',cancelled:'已取消'}
const variableHint = ['sms.sender', 'sms.content', 'device.id'].map(key => '{'+'{'+key+'}'+'}').join('、')
const stepLabels: Record<string,string> = {notify:'发送通知',delay:'等待',task:'执行定时任务'}
const form = ref<Definition>(fresh())
function fresh(): Definition { return {name:'',enabled:false,trigger:{kind:'manual',interval_seconds:3600},steps:[{kind:'notify',text:''}]} }
const recentRuns = computed(() => runs.value.slice(0,20))
async function load() {
 try { const [f,r] = await Promise.all([api.get<{workflows:Flow[]}>('/workflows'),api.get<{runs:Run[]}>('/workflow-runs')]); flows.value=f.data.workflows; runs.value=r.data.runs; error.value='' }
 catch(e) { error.value=toAppError(e).message }
 finally {loading.value=false}
}
onMounted(async()=>{void load();const result=await automationService.list();if(result.ok)tasks.value=result.data})
usePollingScheduler(load,10000,{enabled:computed(()=>workspace.value==='workflows'&&!editor.value),backgroundIntervalMs:60000})
function open(flow?:Flow) { editingID.value=flow?.id??null;form.value=flow?JSON.parse(JSON.stringify(flow.definition)):fresh();editor.value=true }
function addStep() {if(form.value.steps.length<20)form.value.steps.push({kind:'notify',text:''})}
function move(index:number,delta:number){const target=index+delta;if(target<0||target>=form.value.steps.length)return;const copy=[...form.value.steps];[copy[index],copy[target]]=[copy[target]!,copy[index]!];form.value.steps=copy}
function stepTypeChanged(index:number){const kind=form.value.steps[index]!.kind;form.value.steps[index]={kind,...kind==='delay'?{seconds:5}:kind==='task'?{task_id:tasks.value[0]?.id}:{text:''}}}
async function save(){
 if(saving.value)return
 if(!form.value.name.trim()){ElMessage.error('请输入工作流名称');return}
 saving.value=true
 try {const id=editingID.value;if(id===null)await api.post('/workflows',form.value);else await api.put(`/workflows/${id}`,form.value);editor.value=false;ElMessage.success('工作流已保存');await load()}
 catch(e){ElMessage.error(toAppError(e).message)}finally{saving.value=false}
}
async function run(flow:Flow){
 if(busy.value!==null)return
 const ok=await ElMessageBox.confirm('将依次执行所有步骤。关联任务可能发送短信或发起通话，确认立即运行？','运行工作流',{confirmButtonText:'运行',cancelButtonText:'取消',type:'warning'}).then(()=>true).catch(()=>false)
 if(!ok)return;busy.value=flow.id
 try{await api.post(`/workflows/${flow.id}/actions/run`);ElMessage.success('已加入执行队列');await load()}catch(e){ElMessage.error(toAppError(e).message)}finally{busy.value=null}
}
async function remove(flow:Flow){
 const ok=await ElMessageBox.confirm('删除此工作流？已完成的运行记录会保留，正在执行的动作不会被强行撤回。','删除工作流',{confirmButtonText:'删除',cancelButtonText:'取消',type:'warning'}).then(()=>true).catch(()=>false)
 if(!ok)return
 try{await api.delete(`/workflows/${flow.id}`);await load()}catch(e){ElMessage.error(toAppError(e).message)}
}
function triggerLabel(d:Definition){return d.trigger.kind==='sms_received'?'收到短信':d.trigger.kind==='interval'?`每 ${d.trigger.interval_seconds} 秒`:'手动触发'}
</script>
<template>
 <div>
  <div class="next-proxy-toolbar"><nav class="next-segments" aria-label="自动化类型"><button :class="{active:workspace==='workflows'}" @click="workspace='workflows'">事件工作流</button><button :class="{active:workspace==='tasks'}" @click="workspace='tasks'">定时任务</button></nav></div>
  <AutomaticTasks v-if="workspace==='tasks'" />
  <section v-else>
   <PageHeader title="自动化" subtitle="收到短信或按时间触发，按顺序执行多个步骤"><template #actions><el-button @click="load" :loading="loading">刷新</el-button><el-button type="primary" @click="open()">新建工作流</el-button></template></PageHeader>
   <el-alert v-if="error" type="error" :title="error" :closable="false" show-icon class="mb-4" />
   <div v-if="loading" role="status">正在读取工作流…</div>
   <div v-else-if="flows.length===0&&!error" class="next-proxy-card"><h2>创建第一个工作流</h2><p>例如：收到指定短信 → 等待 5 秒 → 发送 QQ/TG 通知。现有定时任务仍保留在另一个标签中。</p><el-button @click="open()">新建工作流</el-button></div>
   <article v-for="flow in flows" :key="flow.id" class="next-proxy-card"><header><h2>{{flow.definition.name}}<el-tag :type="flow.definition.enabled?'success':'info'">{{flow.definition.enabled?'已启用':'已停用'}}</el-tag></h2><div class="flex gap-2 flex-wrap"><el-button :loading="busy===flow.id" :disabled="busy!==null" @click="run(flow)">立即运行</el-button><el-button @click="open(flow)">编辑</el-button><el-button type="danger" plain @click="remove(flow)">删除</el-button></div></header><p>{{triggerLabel(flow.definition)}} · {{flow.definition.steps.length}} 个步骤</p><ol class="workflow-step-summary"><li v-for="(step,index) in flow.definition.steps" :key="index"><span>{{index+1}}</span>{{stepLabels[step.kind]}}</li></ol></article>
   <article class="next-proxy-card"><h2>最近运行记录</h2><p v-if="recentRuns.length===0">暂无运行记录</p><div v-for="r in recentRuns" :key="r.id" class="workflow-run"><div class="flex justify-between gap-3 flex-wrap"><strong>#{{r.id}} · {{flows.find(f=>f.id===r.flow_id)?.definition.name||'已删除工作流'}}</strong><span>{{statusLabels[r.status]||r.status}} · {{new Date(r.created_at).toLocaleString('zh-CN')}}</span></div><p v-if="r.error">{{r.error}}</p><ol><li v-for="(step,index) in r.results" :key="index">{{index+1}}. {{stepLabels[step.kind]}}：{{statusLabels[step.status]||step.status}} {{step.error}}</li></ol></div></article>
  </section>
  <el-drawer v-model="editor" :title="editingID===null?'新建工作流':'编辑工作流'" size="min(760px,100vw)" :close-on-click-modal="!saving" :close-on-press-escape="!saving" :show-close="!saving" append-to-body>
   <el-form label-position="top" @submit.prevent="save">
    <el-form-item label="工作流名称"><el-input v-model="form.name" :disabled="saving" maxlength="80" /></el-form-item>
    <el-form-item label="自动触发"><el-switch v-model="form.enabled" :disabled="saving" active-text="启用" inactive-text="停用" /></el-form-item>
    <el-form-item label="触发方式"><el-select v-model="form.trigger.kind" :disabled="saving"><el-option value="manual" label="仅手动触发"/><el-option value="sms_received" label="收到短信"/><el-option value="interval" label="固定时间间隔"/></el-select></el-form-item>
    <template v-if="form.trigger.kind==='sms_received'"><el-form-item label="设备 ID（留空匹配全部设备）"><el-input v-model="form.trigger.device_id" :disabled="saving" /></el-form-item><el-form-item label="短信包含（留空匹配全部新短信）"><el-input v-model="form.trigger.contains" :disabled="saving" /></el-form-item></template>
    <el-form-item v-if="form.trigger.kind==='interval'" label="间隔（秒，启用后当前周期会执行一次）"><el-input-number v-model="form.trigger.interval_seconds" :min="60" :max="2592000" :disabled="saving" /></el-form-item>
    <p class="next-proxy-description">步骤按顺序执行，失败即停止。发送通知支持 <span v-text="variableHint"></span>。服务重启后不会自动重放执行结果不确定的短信或通话。</p>
    <section v-for="(step,index) in form.steps" :key="index" class="workflow-editor-step"><header><strong>步骤 {{index+1}}</strong><div><el-button size="small" :disabled="saving||index===0" @click="move(index,-1)">上移</el-button><el-button size="small" :disabled="saving||index===form.steps.length-1" @click="move(index,1)">下移</el-button><el-button size="small" :disabled="saving||form.steps.length===1" @click="form.steps.splice(index,1)">移除</el-button></div></header><el-form-item label="动作"><el-select v-model="step.kind" :disabled="saving" @change="stepTypeChanged(index)"><el-option value="notify" label="发送通知（使用现有通知渠道）"/><el-option value="delay" label="等待"/><el-option value="task" label="执行已有定时任务并等待结果"/></el-select></el-form-item><el-form-item v-if="step.kind==='notify'" label="通知内容"><el-input v-model="step.text" type="textarea" :rows="3" :disabled="saving" /></el-form-item><el-form-item v-if="step.kind==='delay'" label="等待秒数"><el-input-number v-model="step.seconds" :min="1" :max="60" :disabled="saving"/></el-form-item><el-form-item v-if="step.kind==='task'" label="已有任务"><el-select v-model="step.task_id" :disabled="saving" placeholder="选择定时任务"><el-option v-for="task in tasks" :key="task.id" :value="task.id" :label="task.name"/></el-select></el-form-item></section>
    <el-button :disabled="saving||form.steps.length>=20" @click="addStep">添加步骤</el-button>
   </el-form><template #footer><el-button :disabled="saving" @click="editor=false">取消</el-button><el-button type="primary" :loading="saving" @click="save">保存工作流</el-button></template>
  </el-drawer>
 </div>
</template>
<style scoped>
.workflow-step-summary{display:flex;flex-wrap:wrap;gap:12px;padding:0;list-style:none}.workflow-step-summary li{display:flex;gap:8px;align-items:center;background:var(--next-bg);padding:9px 14px;border-radius:15px;font-size:13px}.workflow-step-summary span{color:var(--next-accent);font-weight:700}.workflow-run{border-top:1px solid var(--next-line);padding:18px 0;font-size:13px}.workflow-run ol{padding-left:16px;color:var(--next-muted)}.workflow-editor-step{padding:20px;border:1px solid var(--ui-border);border-radius:20px;margin:18px 0}.workflow-editor-step header{display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:16px}
</style>
