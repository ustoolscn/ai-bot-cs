<template>
  <div class="drawer-tab-pane">
    <div class="toolbar">
      <el-select v-model="selectedGroupId" filterable placeholder="选择群聊" style="width: 320px" @change="loadGroupMemories">
        <el-option v-for="g in groupConversations" :key="g.id" :value="g.id" :label="`${g.botName} · ${g.name}`" />
      </el-select>
      <el-button type="primary" plain :disabled="!selectedGroupId" :loading="digesting" @click="digestGroupNow">立即整理群记忆</el-button>
      <span class="spacer" />
      <span v-if="groupMemData.lastDigestAt" class="muted">上次整理：{{ formatTime(groupMemData.lastDigestAt) }}</span>
    </div>

    <section v-if="selectedGroupId" class="panel vibe-card cyber-panel">
      <strong>当前群氛围：</strong>
      <span>{{ groupMemData.groupVibe || '还没有整理出群氛围，群聊活跃后会自动提炼，或点击上方“立即整理群记忆”。' }}</span>
    </section>

    <section class="panel table-panel fill" v-loading="loading">
      <el-table row-key="id" height="100%" :data="groupMemData.items">
        <template #empty>
          <EmptyState
            mood="thinking"
            :title="selectedGroupId ? '暂无群情景记忆' : '先选择一个群聊'"
            description="机器人会定期总结群里近期讨论的热点话题、群梗和重要事件。"
          />
        </template>
        <el-table-column label="类型" width="100">
          <template #default="{ row }">{{ groupKindText[row.kind] || row.kind }}</template>
        </el-table-column>
        <el-table-column label="情景内容" prop="content" min-width="260" />
        <el-table-column label="重要度" width="90" prop="importance" />
        <el-table-column label="有效期至" width="150">
          <template #default="{ row }">{{ row.expiresAt ? formatTime(row.expiresAt) : '长期' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="80" fixed="right">
          <template #default="{ row }">
            <el-button link type="danger" @click="removeGroupMemory(row.id)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import EmptyState from '@/components/EmptyState.vue'
import { agentApi, formatTime, type GroupMemoryItem } from '@/api/agent'
import { useCatalogStore } from '@/stores/catalog'
import { groupKindText } from './constants'
import type { Conversation } from '@/types'

const catalog = useCatalogStore()
const groupConversations = ref<Conversation[]>([])
const selectedGroupId = ref('')
const loading = ref(false)
const digesting = ref(false)
const groupMemData = ref<{ groupVibe: string; lastDigestAt?: string; items: GroupMemoryItem[] }>({
  groupVibe: '',
  items: [],
})

async function load(forceConversations = false) {
  const list = await catalog.fetchConversations(forceConversations)
  groupConversations.value = list.filter(c => c.type === 'group')
  if (!selectedGroupId.value && groupConversations.value.length) {
    selectedGroupId.value = groupConversations.value[0].id
  }
  if (selectedGroupId.value) await loadGroupMemories()
}

async function loadGroupMemories() {
  if (!selectedGroupId.value) return
  loading.value = true
  try {
    groupMemData.value = await agentApi.groupMemories.list(selectedGroupId.value)
  } finally {
    loading.value = false
  }
}

async function digestGroupNow() {
  if (!selectedGroupId.value) return
  digesting.value = true
  try {
    await agentApi.groupMemories.digest(selectedGroupId.value)
    ElMessage.success('群情景记忆整理完成')
    await loadGroupMemories()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '整理失败')
  } finally {
    digesting.value = false
  }
}

async function removeGroupMemory(id: string) {
  await agentApi.groupMemories.remove(id)
  await loadGroupMemories()
}

defineExpose({ load, loadGroupMemories, loading })
</script>

<style scoped>
.drawer-tab-pane { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 12px; }
.drawer-tab-pane .toolbar { margin-bottom: 0; }
.vibe-card { padding: 12px 16px; font-size: 13px; }
.table-panel { display: flex; flex-direction: column; min-height: 300px; flex: 1; padding: 0; overflow: hidden; }
.table-panel > .el-table { flex: 1; min-height: 0; }
</style>
