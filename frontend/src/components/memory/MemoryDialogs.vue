<template>
  <!-- 编辑记忆弹窗 -->
  <el-dialog
    :model-value="memoryDialog"
    title="编辑记忆"
    width="560px"
    append-to-body
    @update:model-value="(v: boolean) => $emit('update:memoryDialog', v)"
  >
    <el-form label-position="top">
      <div class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>记忆正文</strong></div>
          <el-form-item label="内容"><el-input v-model="memoryForm.content" type="textarea" :rows="3" /></el-form-item>
        </div>
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>分类、权重与标签</strong></div>
          <div class="dialog-two">
            <el-form-item label="类型">
              <el-select v-model="memoryForm.kind" style="width: 100%">
                <el-option v-for="(v, k) in kindText" :key="k" :label="v" :value="k" />
              </el-select>
            </el-form-item>
            <el-form-item label="重要度 (1-10)">
              <el-input-number v-model="memoryForm.importance" :min="1" :max="10" style="width: 100%" />
            </el-form-item>
          </div>
          <el-form-item label="情绪标记"><el-input v-model="memoryForm.emotionTag" placeholder="例如：开心、委屈、共鸣（选填）" /></el-form-item>
          <div class="dialog-checks">
            <el-checkbox v-model="memoryForm.pinned">常驻（每次回复优先带上）</el-checkbox>
            <el-checkbox v-model="memoryForm.resolved">已解决（降低问题类记忆权重）</el-checkbox>
          </div>
        </div>
      </div>
    </el-form>
    <template #footer>
      <el-button @click="$emit('update:memoryDialog', false)">取消</el-button>
      <el-button type="primary" @click="$emit('saveMemory')">保存记忆</el-button>
    </template>
  </el-dialog>

  <!-- 合并人物弹窗 -->
  <el-dialog
    :model-value="mergeDialog"
    title="合并为同一人物"
    width="500px"
    append-to-body
    @update:model-value="(v: boolean) => $emit('update:mergeDialog', v)"
  >
    <div class="dlg-stack">
      <div class="dlg-tip-box">
        将另一个人物的跨群/私聊身份、记忆与关系合并到「{{ selectedSubject?.displayName || '当前人物' }}」名下（不会丢失任何记录）。
      </div>
      <div class="dlg-section">
        <div class="dlg-section-head"><strong>选择目标人物</strong></div>
        <el-select
          :model-value="mergeTargetId"
          filterable
          placeholder="选择要合并进来的人物"
          style="width: 100%"
          @update:model-value="(v: string) => $emit('update:mergeTargetId', v)"
        >
          <el-option
            v-for="s in subjects.filter(x => x.id !== selectedSubject?.id)"
            :key="s.id"
            :value="s.id"
            :label="`${s.displayName || '未命名'}（${s.interactionTurns}轮 / ${s.memoryCount}记忆）`"
          />
        </el-select>
      </div>
    </div>
    <template #footer>
      <el-button @click="$emit('update:mergeDialog', false)">取消</el-button>
      <el-button type="primary" :disabled="!mergeTargetId" :loading="merging" @click="$emit('confirmMerge')">确认合并</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { kindText } from './constants'
import type { SubjectSummary } from '@/types/agent'

export interface MemoryEditForm {
  id: string
  content: string
  kind: string
  importance: number
  emotionTag: string
  pinned: boolean
  resolved: boolean
}

defineProps<{
  memoryDialog: boolean
  memoryForm: MemoryEditForm
  mergeDialog: boolean
  mergeTargetId: string
  merging: boolean
  selectedSubject: SubjectSummary | null
  subjects: SubjectSummary[]
}>()

defineEmits<{
  (e: 'update:memoryDialog', value: boolean): void
  (e: 'saveMemory'): void
  (e: 'update:mergeDialog', value: boolean): void
  (e: 'update:mergeTargetId', value: string): void
  (e: 'confirmMerge'): void
}>()
</script>

<style scoped>
.dialog-two { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.dialog-checks { display: flex; gap: 16px; }
</style>
