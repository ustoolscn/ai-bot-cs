<template>
  <section class="panel">
    <div class="panel-head">
      <div><h2>群公告与入群须知</h2><p>按需读取 QQ 的最新内容，仅供查询。</p></div>
      <el-button :loading="busy" @click="load(false)">{{ loaded ? '刷新公告' : '查看公告' }}</el-button>
    </div>
    <div v-if="loaded" class="panel-body">
      <p v-if="!items.length" class="muted">本群暂无公告或入群须知。</p>
      <article v-for="(item, index) in items" :key="index">
        <strong>{{ item.type === 'instruction' ? '入群须知' : item.pinned ? '置顶公告' : '群公告' }}</strong>
        <p class="muted">{{ item.publisherName || '发布人未知' }} · {{ new Date(item.publishedAt).toLocaleString() }}<template v-if="item.type === 'announcement'"> · {{ item.readCount }} 人已读</template></p>
        <p class="body">{{ item.content }}</p>
        <a v-for="(url, i) in item.images" :key="i" :href="url" target="_blank" rel="noopener noreferrer">
          <img :src="url" loading="lazy" referrerpolicy="no-referrer" :alt="'公告配图 ' + (i + 1)" />
        </a>
      </article>
      <el-button v-if="cursor" :loading="busy" @click="load(true)">加载更多公告</el-button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { qqGroup } from '@/api/qqGroup'
import type { QQAnnouncementPage } from '@/types'

const props = defineProps<{ conversationId: string }>()
const items = ref<QQAnnouncementPage['items']>([])
const loaded = ref(false)
const busy = ref(false)
const cursor = ref('')
async function load(more: boolean) {
  if (busy.value) return
  busy.value = true
  try {
    const page = await qqGroup.announcements(props.conversationId, more ? cursor.value : '')
    items.value = more ? [...items.value, ...page.items] : page.items
    cursor.value = page.nextCursor
    loaded.value = true
  } catch (e) { ElMessage.error(e instanceof Error ? e.message : '查询群公告失败') }
  finally { busy.value = false }
}
</script>

<style scoped>
article { margin-bottom: 16px; overflow-wrap: anywhere; }
.body { white-space: pre-wrap; margin: 8px 0; }
img { width: 84px; height: 84px; object-fit: cover; margin-right: 8px; border-radius: 6px; }
</style>
