<template>
  <section class="panel">
    <div class="panel-head">
      <div><h2>新人智能欢迎</h2><p>新人进群时，沿用{{ conversation.serviceName || '当前 AI 客服' }}的人设，主动 @ 新人打招呼。</p></div>
      <el-switch :model-value="conversation.welcomeEnabled" :loading="saving" aria-label="新人智能欢迎" @change="toggle" />
    </div>
    <div class="panel-body">
      <p class="muted">每次欢迎占用一条 QQ 主动消息额度。同一成员在本群 24 小时内最多欢迎一次。需订阅群成员加入事件。</p>
      <p v-if="!conversation.enabled" class="danger-text">会话已停用，暂停欢迎。</p>
      <p v-else-if="state?.allowProactiveMsg === false" class="danger-text">本群已关闭主动消息，欢迎暂停。请群主或管理员在 QQ 中开启。</p>
      <p v-else-if="state?.allowProactiveMsg == null" class="muted">主动消息权限未知。开启欢迎后将尝试发送，以 QQ 实际授权为准。</p>
    </div>
  </section>
  <section class="panel">
    <div class="panel-head">
      <div><h2>机器人群内状态</h2><p>{{ state ? '最近更新于 ' + new Date(state.updatedAt).toLocaleString() : '等待 QQ 事件，或手动查询当前状态。' }}</p></div>
      <el-button :icon="Refresh" :loading="loading" @click="refresh">刷新状态</el-button>
    </div>
    <div class="panel-body">
      <p v-if="error" class="danger-text">{{ error }}{{ state ? '，下方保留上次记录。' : '' }}</p>
      <dl class="detail-list">
        <div><dt>群内角色</dt><dd>{{ state?.memberRole ? roles[state.memberRole] : '未知' }}</dd></div>
        <div><dt>主动消息</dt><dd>{{ state?.allowProactiveMsg == null ? '未知' : state.allowProactiveMsg ? '已开启' : '已关闭' }}</dd></div>
        <div><dt>接收范围</dt><dd>{{ state?.recvMsgSetting ? scopeNames[state.recvMsgSetting] : '未知' }}</dd></div>
        <div><dt>全量消息记录</dt><dd>{{ conversation.hasFullMessageEvents ? '曾收到' : '未收到' }}</dd></div>
        <div v-for="(label, key) in grants" :key="key"><dt>{{ label }}</dt><dd>{{ grantText(state?.adminPermissions?.[key]) }}</dd></div>
      </dl>
      <p v-if="conversation.triggerMode === 'smart'" class="muted">{{ smartHint(conversation) }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import type { Conversation } from '@/types'
import { qqGroup } from '@/api/qqGroup'
import { grantText, scopeNames, smartHint } from '@/utils/qqGroup'

const props = defineProps<{ conversation: Conversation }>()
const emit = defineEmits<{ updated: [] }>()
const roles = { owner: '群主', member: '普通成员', admin: '管理员' }
const grants = { remove_member: '移除成员', recall_others_message: '撤回他人消息', at_all_members: '@全体成员' }
const state = computed(() => props.conversation.qqBotState)
const saving = ref(false)
const loading = ref(false)
const error = ref('')

async function toggle(value: string | number | boolean) {
  saving.value = true
  try {
    await qqGroup.welcome(props.conversation.id, Boolean(value))
    emit('updated')
    ElMessage.success(value ? '已开启新人智能欢迎' : '已关闭新人智能欢迎')
  } catch (e) { ElMessage.error(e instanceof Error ? e.message : '保存失败') }
  finally { saving.value = false }
}

async function refresh() {
  loading.value = true
  error.value = ''
  try {
    await qqGroup.refresh(props.conversation.id)
    emit('updated')
    ElMessage.success('群内状态已更新')
  } catch (e) {
    error.value = e instanceof Error ? e.message : '查询群内状态失败'
    ElMessage.error(error.value)
  } finally { loading.value = false }
}
</script>
