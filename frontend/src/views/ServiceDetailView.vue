<template>
  <div ref="pageRef" class="content-page">
    <PageHeader :title="isNew ? '添加 AI 客服' : form?.name || 'AI 客服'" :back="{ label: (botName || '机器人') + ' 的 AI 客服', to: { name: 'bot-services', params: { id: botId } } }">
      <el-button v-if="!isNew && form" :icon="Delete" :loading="removing" @click="remove">删除客服</el-button>
    </PageHeader>

    <div v-if="form" class="settings-layout">
      <nav class="settings-toc" aria-label="设置目录">
        <a v-for="s in sections" :key="s.id" :class="{ active: activeSection === s.id }" @click="scrollTo(s.id)">{{ s.label }}</a>
      </nav>

      <div class="settings-sections">
        <section id="basic" class="settings-section">
          <header><h2>基本信息</h2><p>名称、职责，以及这个客服用到的模型。</p></header>
          <div class="settings-card">
            <el-form label-position="top">
              <el-form-item label="客服名称"><el-input v-model="form.name" maxlength="20" style="max-width: 320px" /></el-form-item>
              <el-form-item label="职责"><el-input v-model="form.instructions" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="例如：负责网站 A 的接入、价格和分组问题" /></el-form-item>
            </el-form>
            <div class="setting-row"><div><strong>对话模型</strong></div>
              <el-select v-model="form.chatProfileId" clearable :value-on-clear="''" placeholder="系统默认"><el-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="m.name + ' · ' + m.model" :disabled="m.status === 'offline'" /></el-select></div>
            <div class="setting-row"><div><strong>辅助模型</strong><span>改写、摘要、记忆提取</span></div>
              <el-select v-model="form.simpleProfileId" clearable :value-on-clear="''" placeholder="跟随通用设置"><el-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="m.name" :disabled="m.status === 'offline'" /></el-select></div>
            <div class="setting-row"><div><strong>群消息判断模型</strong><span>判断群消息要不要接话，以及审核入群申请</span></div>
              <el-select v-model="form.decisionProfileId" clearable :value-on-clear="''" placeholder="跟随通用设置"><el-option v-for="m in decisionCandidates" :key="m.id" :value="m.id" :label="m.kind === 'decision' ? `${m.name} · 判断模型` : m.name" :disabled="m.status === 'offline'" /></el-select></div>
            <div class="setting-row"><div><strong>生图模型</strong><span>“生成图片”技能用哪个模型，在“模型”页添加</span></div>
              <el-select v-model="form.imageProfileId" clearable :value-on-clear="''" :placeholder="imageModels.length ? '不使用生图' : '还没有生图模型'"><el-option v-for="m in imageModels" :key="m.id" :value="m.id" :label="m.name + ' · ' + m.model" :disabled="m.status === 'offline'" /></el-select></div>
          </div>
        </section>

        <section id="persona" class="settings-section">
          <header><h2>客服人格</h2><p>这个客服的唯一统一性格：说话风格、人格特征、口癖和示例对话会合成为同一份核心人格，不会互相打架；从官方客服学到的语气也会自动融合吸收到这里。</p></header>
          <div class="settings-card">
            <h3>核心说话风格</h3>
            <el-input v-model="form.settings.stylePrompt" type="textarea" :autosize="{ minRows: 8, maxRows: 18 }" aria-label="说话风格" />
          </div>
          <div v-if="companion" class="settings-card">
            <h3>性格底色与表达特征</h3>
            <el-form label-position="top">
              <el-form-item label="角色背景故事 / 日常身份">
                <el-input v-model="companion.backstory" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" maxlength="1500" show-word-limit placeholder="例如：常年泡在群里写 Go 和折腾各种 AI 模型的老群友，懂技术也爱凑热闹" />
              </el-form-item>
              <div class="two-col-inline">
                <el-form-item label="性格关键词（回车添加）">
                  <el-select v-model="companion.personalityTraits" multiple filterable allow-create default-first-option placeholder="例如：真诚、幽默、懂行" style="width: 100%" />
                </el-form-item>
                <el-form-item label="常用口癖 / 语气词（回车添加）">
                  <el-select v-model="companion.catchphrases" multiple filterable allow-create default-first-option placeholder="例如：哈哈、绝了、稳" style="width: 100%" />
                </el-form-item>
              </div>
            </el-form>
            <div class="setting-row"><div><strong>幽默度</strong><span>越高越爱接梗开玩笑；负面情绪或故障排障时自动压制</span></div><el-slider v-model="companion.humorLevel" :min="0" :max="100" style="width: 220px" /></div>
            <div class="setting-row"><div><strong>温暖度</strong><span>越高越有人情味和生活感</span></div><el-slider v-model="companion.warmthLevel" :min="0" :max="100" style="width: 220px" /></div>
            <div class="setting-row"><div><strong>表情策略</strong></div>
              <el-select v-model="companion.emojiPolicy" style="width: 180px">
                <el-option value="off" label="禁止表情" />
                <el-option value="minimal" label="极简克制" />
                <el-option value="natural" label="自然适量" />
                <el-option value="expressive" label="活泼丰富" />
              </el-select>
            </div>
          </div>
          <div class="settings-card">
            <h3>示例对话</h3>
            <div v-for="(ex, index) in form.settings.examples" :key="index" class="example-row">
              <el-input v-model="ex.question" placeholder="用户问" />
              <el-input v-model="ex.answer" type="textarea" :autosize="{ minRows: 1, maxRows: 4 }" placeholder="客服答" />
              <el-button :icon="Delete" aria-label="删除示例" title="删除示例" @click="form.settings.examples.splice(index, 1)" />
            </div>
            <el-button :icon="Plus" @click="form.settings.examples.push({ question: '', answer: '' })">添加示例</el-button>
          </div>
        </section>

        <section v-if="companion" id="interaction" class="settings-section">
          <header><h2>互动与陪伴机制</h2><p>只控制同一份人格在不同场景下的对话节奏、情绪感知与防打扰策略，不再另起第二套性格。</p></header>
          <div class="settings-card">
            <div class="setting-row"><div><strong>启用动态场景调制与陪伴机制</strong><span>根据对方情绪、关系熟度与消息意图，自动在业务解答、情绪接话、闲聊与简短应和之间切换节奏</span></div><el-switch v-model="companion.enabled" /></div>
            <template v-if="companion.enabled">
              <div class="setting-row"><div><strong>实时情绪与模式感知（小模型）</strong><span>回复前识别吐槽、反话、简短附和或正式求助，避免对吐槽说教或反复复读</span></div><el-switch v-model="companion.realTimeEmotion" /></div>
              <div class="setting-row"><div><strong>群聊无 @ 主动搭茬</strong><span>群友吐槽、聊到人设话题或冷场时自然搭一两句</span></div>
                <el-select v-model="companion.groupChimeIn" style="width: 180px">
                  <el-option value="off" label="关闭（仅点名/求助）" />
                  <el-option value="restrained" label="克制（间隔≥15分钟）" />
                  <el-option value="moderate" label="适中（推荐）" />
                  <el-option value="active" label="活跃（更像活人群友）" />
                </el-select>
              </div>
              <div v-if="companion.groupChimeIn !== 'off'" class="setting-row"><div><strong>同群搭茬冷却时间</strong></div><span><el-input-number v-model="companion.chimeInCooldownMinutes" :min="1" :max="120" /><span class="unit-label">分钟</span></span></div>
              <div class="setting-row"><div><strong>深夜免打扰时段（北京时间）</strong><span>免打扰期间不主动搭茬，也不发主动关怀</span></div>
                <span class="hours-range">
                  <el-time-select v-model="companion.quietHoursStart" start="00:00" end="23:30" step="00:30" placeholder="开始" />
                  <span class="unit-label">至</span>
                  <el-time-select v-model="companion.quietHoursEnd" start="00:00" end="23:30" step="00:30" placeholder="结束" />
                </span>
              </div>
              <div class="setting-row"><div><strong>时段作息氛围</strong><span>清晨/深夜带有轻微符合时间的聊天氛围</span></div><el-switch v-model="companion.circadianAware" /></div>
              <div class="setting-row"><div><strong>动态打字延迟与语义拆条</strong><span>业务长回复可拆成自然短句并模拟打字停顿；短回与吐槽不拆条</span></div><el-switch v-model="companion.dynamicTypingDelay" /></div>
              <div class="setting-row"><div><strong>私聊发送“正在输入”状态</strong><span>需 QQ 机器人已开通输入状态权限</span></div><el-switch v-model="companion.typingIndicator" /></div>
              <div class="setting-row"><div><strong>慢通道反思整理周期</strong><span>每积累多少轮对话触发一次深度整合与人物档案更新</span></div><span><el-input-number v-model="companion.reflectionIntervalTurns" :min="3" :max="30" /><span class="unit-label">轮</span></span></div>
              <div class="setting-row"><div><strong>克制主动关怀</strong><span>对重要待跟进事件，在经过防打扰自检后主动发去关心</span></div><el-switch v-model="companion.proactiveEnabled" /></div>
              <div v-if="companion.proactiveEnabled" class="setting-row"><div><strong>每人每日主动触达上限</strong></div><span><el-input-number v-model="companion.proactiveDailyBudget" :min="1" :max="10" /><span class="unit-label">条/天</span></span></div>
            </template>
          </div>
        </section>

        <section id="timing" class="settings-section">
          <header><h2>连续消息合并</h2><p>用户连发几条时，等说完再合在一起回复。</p></header>
          <div class="settings-card">
            <div class="setting-row"><div><strong>等对方说完</strong><span>最后一条之后这么久没有新消息，才把几段合起来回复</span></div><span><el-input-number v-model="form.settings.replyQuietSeconds" :min="1" :max="form.settings.replyMaxWaitSeconds" /><span class="unit-label">秒</span></span></div>
            <div class="setting-row"><div><strong>最多等待</strong><span>从第一条算起，到时间就回复</span></div><span><el-input-number v-model="form.settings.replyMaxWaitSeconds" :min="form.settings.replyQuietSeconds" :max="120" /><span class="unit-label">秒</span></span></div>
          </div>
        </section>

        <section id="live" class="settings-section">
          <header><h2>网站实时数据</h2><p>接入这个客服负责的网站，回答价格、分组和服务状态。</p></header>
          <div class="settings-card">
            <div class="setting-row"><div><strong>启用</strong></div><el-switch v-model="live.enabled" /></div>
            <template v-if="live.enabled">
              <div class="setting-row"><div><strong>网站地址</strong></div><el-input v-model="live.baseUrl" placeholder="https://" /></div>
              <div class="setting-row stack"><div><strong>状态图样式</strong><span>用户问分组或服务状态时，用网站实时数据画成图片发出，并由 AI 写一句结论</span></div>
                <StatusStylePicker v-model="statusStyle" /></div>
              <div v-if="statusStyle === 'page'" class="setting-row"><div><strong>状态页地址</strong><span>截取这个网页发给用户</span></div><el-input v-model="live.statusPageUrl" placeholder="https://" /></div>
              <div class="setting-row"><div><strong>系统访问令牌</strong><span>只有价格页需要登录时才填</span></div>
                <div class="token-field">
                  <el-input v-model="accessToken" type="password" show-password :placeholder="live.hasAccessToken && !clearToken ? '已保存，留空不修改' : '可不填'" />
                  <el-button v-if="live.hasAccessToken && !clearToken" link type="danger" @click="clearToken = true; accessToken = ''">清除令牌</el-button>
                </div>
              </div>
              <div class="setting-row"><div><strong>用户 ID</strong></div><el-input v-model="live.userId" /></div>
              <div class="setting-row"><div><strong>公告和异常分组放进提示词</strong></div><el-switch v-model="live.injectSnapshot" /></div>
              <div class="setting-row"><div><strong>报价附带说明</strong></div><el-input v-model="live.priceNote" /></div>
            </template>
          </div>
          <div v-if="!isNew" class="settings-card live-card">
            <LiveDataPanel ref="livePanel" :source="liveSource" :blocked-reason="liveBlockedReason" />
          </div>
        </section>

        <section id="knowledge" class="settings-section">
          <header><h2>知识库</h2><p>回答前检索哪些知识库。</p></header>
          <div class="settings-card">
            <div class="setting-row"><div><strong>跟随群里绑定的知识库</strong></div><el-switch :model-value="form.settings.knowledgeBaseIds === null" @update:model-value="(v: string | number | boolean) => form!.settings.knowledgeBaseIds = v ? null : []" /></div>
            <div v-if="form.settings.knowledgeBaseIds !== null" class="setting-row stack">
              <el-select v-model="form.settings.knowledgeBaseIds" multiple placeholder="不选则不检索知识库" style="width: 100%"><el-option v-for="kb in knowledgeBases" :key="kb.id" :label="kb.name" :value="kb.id" /></el-select>
            </div>
          </div>
        </section>

        <section id="skills" class="settings-section">
          <header><h2>技能与工具</h2><p>回复时可以调用的工具和技能。</p></header>
          <div class="settings-card">
            <div class="setting-row"><div><strong>允许调用工具</strong></div><el-switch v-model="form.settings.toolsEnabled" /></div>
            <template v-if="form.settings.toolsEnabled">
              <div class="setting-row"><div><strong>一次回复最多调用几轮</strong></div><el-input-number v-model="form.settings.maxToolSteps" :min="1" :max="8" /></div>
              <div class="setting-row"><div><strong>使用全部已启用的工具</strong></div><el-switch :model-value="form.settings.toolNames === null" @update:model-value="(v: string | number | boolean) => form!.settings.toolNames = v ? null : toolOptions.map(t => t.name)" /></div>
              <div v-if="form.settings.toolNames !== null" class="setting-row stack">
                <el-checkbox-group v-model="form.settings.toolNames" class="pick-grid">
                  <el-checkbox v-for="t in toolOptions" :key="t.name" :value="t.name"><span class="pick-name">{{ t.label }}</span></el-checkbox>
                </el-checkbox-group>
              </div>
            </template>
            <div class="setting-row"><div><strong>使用全部已启用的技能</strong></div><el-switch :model-value="form.settings.skillIds === null" @update:model-value="(v: string | number | boolean) => form!.settings.skillIds = v ? null : skills.filter(s => s.id).map(s => s.id!)" /></div>
            <div v-if="form.settings.skillIds !== null" class="setting-row stack">
              <el-checkbox-group v-model="form.settings.skillIds" class="pick-grid">
                <el-checkbox v-for="s in skills" :key="s.id" :value="s.id" :disabled="!s.enabled"><span class="pick-name">{{ s.name }}</span></el-checkbox>
              </el-checkbox-group>
            </div>
          </div>
        </section>

        <section id="learning" class="settings-section">
          <header><h2>学习与转人工</h2><p>自动质检、从官方客服学习、转人工后机器人安静多久，以及几点到几点可以转人工。</p></header>
          <div class="settings-card">
            <div class="setting-row"><div><strong>每轮自动质检</strong></div><el-switch v-model="form.settings.evaluationEnabled" /></div>
            <div class="setting-row"><div><strong>从官方客服的回答里学习</strong></div><el-switch v-model="form.settings.staffMiningEnabled" /></div>
            <div class="setting-row"><div><strong>已有同主题知识时自动覆盖更新</strong><p>同一问题得出新结论（如模型恢复可用、规则变更）时，自动原地更新旧条目并重算索引。</p></div><el-switch v-model="form.settings.autoOverwriteKnowledge" /></div>
            <div class="setting-row"><div><strong>可信度够高时自动发布</strong></div><el-switch v-model="form.settings.autoPublishStaff" /></div>
            <div v-if="form.settings.autoPublishStaff" class="setting-row stack"><div><strong>自动发布门槛</strong></div><el-slider v-model="form.settings.autoPublishMinConfidence" :min="0.5" :max="1" :step="0.05" show-input /></div>
            <div class="setting-row"><div><strong>候选知识发布到</strong></div>
              <el-select v-model="form.settings.learningKnowledgeBaseId" clearable placeholder="选择知识库"><el-option v-for="kb in knowledgeBases" :key="kb.id" :label="kb.name" :value="kb.id" /></el-select></div>
            <div class="setting-row"><div><strong>转人工后安静</strong></div><span><el-input-number v-model="form.settings.handoffPauseMinutes" :min="1" :max="1440" /><span class="unit-label">分钟</span></span></div>
            <div class="setting-row"><div><strong>只在人工服务时间内转人工</strong><p>北京时间，每天相同。时间外不会转人工，机器人会告诉用户人工的在线时间；已经转人工的对话不受影响。</p></div><el-switch v-model="hours.enabled" /></div>
            <Transition name="hours-row">
              <div v-if="hours.enabled" class="setting-row"><div><strong>人工服务时间</strong><p v-if="overnight">结束早于开始，表示跨过午夜到第二天。</p></div>
                <span class="hours-range">
                  <el-time-select v-model="hours.start" start="00:00" end="23:30" step="00:30" :clearable="false" aria-label="开始时间" />
                  <span class="unit-label">至</span>
                  <el-time-select v-model="hours.end" start="00:00" end="23:30" step="00:30" :clearable="false" aria-label="结束时间" />
                </span>
              </div>
            </Transition>
          </div>
        </section>

        <transition name="save-bar">
          <div v-if="dirty" class="save-bar" role="status">
            <el-icon><WarningFilled /></el-icon>
            <span>有未保存的修改</span>
            <span class="spacer" />
            <el-button v-if="!isNew" @click="discard">放弃修改</el-button>
            <el-button type="primary" :loading="saving" :disabled="!form.name.trim()" @click="save">{{ isNew ? '创建客服' : '保存设置' }}</el-button>
          </div>
        </transition>
      </div>
    </div>
    <section v-else-if="loadError" class="panel"><EmptyState mood="thinking" title="加载失败" :description="loadError"><el-button @click="load()">重新加载</el-button></EmptyState></section>
    <div v-else class="settings-layout"><div class="skeleton" style="height: 240px" /><div class="skeleton" style="height: 520px; border-radius: var(--radius)" /></div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRouter } from 'vue-router'
import { Delete, Plus, WarningFilled } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import LiveDataPanel from '@/components/agent/LiveDataPanel.vue'
import StatusStylePicker from '@/components/agent/StatusStylePicker.vue'
import { api } from '@/api'
import { agentApi, defaultCompanionSettings, type Skill, type StatusImageStyle } from '@/api/agent'
import { botServices, type BotService, type HandoffHours } from '@/api/services'
import { animateStagger } from '@/utils/motion'
import type { KnowledgeBase, ModelProfile } from '@/types'

const pageRef = ref<HTMLElement>()
const props = defineProps<{ botId: string; serviceId: string }>()
const router = useRouter()
const sections = [
  { id: 'basic', label: '基本信息' },
  { id: 'persona', label: '客服人格' },
  { id: 'interaction', label: '互动与陪伴' },
  { id: 'timing', label: '连续消息合并' },
  { id: 'live', label: '网站实时数据' },
  { id: 'knowledge', label: '知识库' },
  { id: 'skills', label: '技能与工具' },
  { id: 'learning', label: '学习与转人工' },
]
const toolLabels: Record<string, string> = {
  publish_html_page: '发布网页链接', render_html_image: 'HTML 排版成图片', search_knowledge: '检索知识库', get_model_price: '查询模型价格',
  get_service_status: '查询服务状态', get_group_status: '查询分组状态', get_announcements: '获取网站公告', remember_user_fact: '记住用户信息',
  handoff_to_human: '转人工', quote_previous_reply: '引用之前的回复', generate_image: '生成图片',
}

const isNew = computed(() => props.serviceId === 'new')
const form = ref<BotService | null>(null)
const snapshot = ref('')
const hours = ref<HandoffHours>({ enabled: false, start: '09:00', end: '18:00' })
const hoursSnapshot = ref(JSON.stringify(hours.value))
const hoursDirty = computed(() => JSON.stringify(hours.value) !== hoursSnapshot.value)
const overnight = computed(() => hours.value.end < hours.value.start)
function applyHours(value: HandoffHours) { hours.value = { ...value }; hoursSnapshot.value = JSON.stringify(hours.value) }
const botName = ref('')
const models = ref<ModelProfile[]>([])
const knowledgeBases = ref<KnowledgeBase[]>([])
const skills = ref<Skill[]>([])
const toolOptions = ref<Array<{ name: string; label: string }>>([])
const loadError = ref('')
const saving = ref(false)
const accessToken = ref('')
const clearToken = ref(false)
const activeSection = ref('basic')
const livePanel = ref<InstanceType<typeof LiveDataPanel> | null>(null)
const chatModels = computed(() => models.value.filter(m => m.kind === 'chat'))
// 群消息判断可以用对话模型，也可以用只做判断的模型（如 TypeSafe Jev），判断模型排在前面
const decisionCandidates = computed(() => [...models.value.filter(m => m.kind === 'decision'), ...chatModels.value])
const imageModels = computed(() => models.value.filter(m => m.kind === 'image'))
const live = computed(() => form.value!.settings.liveData)
const companion = computed(() => form.value!.settings.companion)
// 旧配置没有样式字段：填过状态页地址的沿用截网页，否则默认简报
const statusStyle = computed({
  get: () => live.value.statusImageStyle || (live.value.statusPageUrl ? 'page' : 'brief'),
  set: (value: StatusImageStyle) => { live.value.statusImageStyle = value },
})
const liveSource = computed(() => botServices(props.botId).liveData(props.serviceId))
const dirty = computed(() => !!form.value && (isNew.value || JSON.stringify(form.value) !== snapshot.value || hoursDirty.value || !!accessToken.value.trim() || clearToken.value))
const liveBlockedReason = computed(() => {
  if (dirty.value) return '先保存修改再同步。'
  if (!JSON.parse(snapshot.value || '{}')?.settings?.liveData?.enabled) return '启用并保存后才能同步。'
  return ''
})

function apply(value: BotService) {
  value.settings.examples = value.settings.examples || []
  value.settings.companion = {
    ...defaultCompanionSettings(),
    ...(value.settings.companion || {}),
    personalityTraits: value.settings.companion?.personalityTraits || defaultCompanionSettings().personalityTraits,
    catchphrases: value.settings.companion?.catchphrases || [],
  }
  value.settings.replyQuietSeconds = value.settings.replyQuietSeconds || 6
  value.settings.replyMaxWaitSeconds = value.settings.replyMaxWaitSeconds || 20
  value.settings.liveData.statusPageUrl = value.settings.liveData.statusPageUrl || ''
  form.value = value
  snapshot.value = JSON.stringify(value)
  accessToken.value = ''
  clearToken.value = false
}

async function load() {
  loadError.value = ''
  try {
    const [list, bots, profiles, kbs, skillList, tools, defaults] = await Promise.all([
      botServices(props.botId).list(), api.bots.list(), api.models.list(), api.knowledge.list(), agentApi.skills.list(), agentApi.tools.list(), agentApi.settings.get(),
    ])
    botName.value = bots.find(b => b.id === props.botId)?.name || ''
    models.value = profiles
    knowledgeBases.value = kbs
    skills.value = skillList
    toolOptions.value = [
      ...tools.builtin.map(t => ({ name: t.name, label: toolLabels[t.name] || t.name })),
      ...tools.custom.filter(t => t.enabled).map(t => ({ name: t.name, label: t.name })),
    ]
    if (isNew.value) {
      apply({
        id: '', name: '', instructions: '', chatProfileId: '', imageProfileId: '', simpleProfileId: '', decisionProfileId: '',
        settings: {
          stylePrompt: defaults.stylePrompt, examples: structuredClone(defaults.examples || []), companion: structuredClone(defaults.companion || defaultCompanionSettings()), toolsEnabled: defaults.toolsEnabled, maxToolSteps: defaults.maxToolSteps,
          skillIds: null, toolNames: null, knowledgeBaseIds: null, evaluationEnabled: defaults.evaluationEnabled, staffMiningEnabled: defaults.staffMiningEnabled,
          autoPublishStaff: defaults.autoPublishStaff, autoOverwriteKnowledge: defaults.autoOverwriteKnowledge ?? true, autoPublishMinConfidence: defaults.autoPublishMinConfidence, learningKnowledgeBaseId: defaults.learningKnowledgeBaseId,
          handoffPauseMinutes: defaults.handoffPauseMinutes, replyQuietSeconds: defaults.replyQuietSeconds || 6, replyMaxWaitSeconds: defaults.replyMaxWaitSeconds || 20, liveData: { ...defaults.liveData, enabled: false, baseUrl: '', hasAccessToken: false, userId: '', statusPageUrl: '' },
        },
      })
    } else {
      const found = list.find(s => s.id === props.serviceId)
      if (!found) { loadError.value = '找不到这个 AI 客服，可能已被删除。'; return }
      apply(found)
      applyHours(await botServices(props.botId).handoffHours(found.id).get())
    }
    nextTick(() => { observeSections(); animateStagger(pageRef.value) })
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : '加载失败'
  }
}

function discard() { if (snapshot.value) apply(JSON.parse(snapshot.value)); applyHours(JSON.parse(hoursSnapshot.value)) }
async function save() {
  if (!form.value || !form.value.name.trim()) return
  if (hours.value.enabled && hours.value.start === hours.value.end) { ElMessage.error('人工服务的开始和结束时间不能相同'); return }
  saving.value = true
  try {
    const record = { ...form.value, settings: { ...form.value.settings, examples: form.value.settings.examples.filter(e => e.question.trim() && e.answer.trim()) } }
    const token = accessToken.value.trim() ? accessToken.value.trim() : clearToken.value ? '' : undefined
    const { id } = await botServices(props.botId).save(record, token)
    if (isNew.value || hoursDirty.value) applyHours(await botServices(props.botId).handoffHours(id || form.value.id).save(hours.value))
    ElMessage.success(isNew.value ? '客服已创建' : '设置已保存')
    snapshot.value = JSON.stringify(form.value)
    if (isNew.value) { await router.replace({ name: 'bot-service', params: { id: props.botId, serviceId: id } }); return }
    await load()
    livePanel.value?.load()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '保存失败')
  } finally { saving.value = false }
}

const removing = ref(false)
let removed = false
async function remove() {
  if (!form.value) return
  const name = snapshot.value ? JSON.parse(snapshot.value).name || '这个客服' : '这个客服'
  try {
    await ElMessageBox.confirm(`删除后无法恢复。原来由「${name}」接待的群会解除绑定，按群自己的接待设置继续运行；它的人设、示例对话、网站接入和人工服务时间一并清除。聊天记录、记忆和质检记录保留。`, `删除 AI 客服「${name}」？`, { confirmButtonText: '删除客服', cancelButtonText: '取消', type: 'warning', confirmButtonClass: 'el-button--danger' })
  } catch { return }
  removing.value = true
  try {
    await botServices(props.botId).remove(form.value.id)
    removed = true
    ElMessage.success(`已删除「${name}」`)
    await router.replace({ name: 'bot-services', params: { id: props.botId } })
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '删除失败')
  } finally { removing.value = false }
}

let observer: IntersectionObserver | undefined
function observeSections() {
  observer?.disconnect()
  observer = new IntersectionObserver((entries) => {
    const visible = entries.filter(e => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
    if (visible[0]) activeSection.value = visible[0].target.id
  }, { rootMargin: '-10% 0px -70% 0px' })
  sections.forEach(s => { const el = document.getElementById(s.id); if (el) observer!.observe(el) })
}
function scrollTo(id: string) { activeSection.value = id; document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' }) }
function beforeUnload(event: BeforeUnloadEvent) { if (dirty.value && !isNew.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(async () => {
  if (removed || !dirty.value || saving.value) return true
  if (isNew.value && !form.value?.name.trim()) return true
  try {
    await ElMessageBox.confirm('还有未保存的修改，离开后会丢失。', '离开此页？', { confirmButtonText: '不保存，离开', cancelButtonText: '留下', type: 'warning' })
    return true
  } catch { return false }
})
watch(() => [props.botId, props.serviceId], () => { form.value = null; load() })
onMounted(() => { load(); window.addEventListener('beforeunload', beforeUnload) })
onBeforeUnmount(() => { observer?.disconnect(); window.removeEventListener('beforeunload', beforeUnload) })
</script>

<style scoped>
.live-card { padding: 20px 24px; }
.live-card :deep(.settings-panel) { border: 0; box-shadow: none; padding: 0; }
.settings-card h3 { margin-bottom: 12px; font-size: 14px; font-weight: 600; }
.pick-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 4px 16px; }
.pick-name { font-size: 13px; }
.token-field { display: flex; align-items: center; gap: 12px; }
.token-field .el-input { width: 280px; }
.setting-row p { margin: 2px 0 0; color: var(--muted); font-size: 12px; line-height: 1.5; }
.two-col-inline { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
@media (max-width: 720px) { .two-col-inline { grid-template-columns: 1fr; } }
.hours-range { display: inline-flex; align-items: center; gap: 8px; }
.hours-range .el-select { width: 112px; }
.hours-row-enter-active, .hours-row-leave-active { transition: opacity var(--dur) var(--ease), transform var(--dur) var(--ease); }
.hours-row-enter-from, .hours-row-leave-to { opacity: 0; transform: translateY(-4px); }
@media (prefers-reduced-motion: reduce) { .hours-row-enter-active, .hours-row-leave-active { transition: none; } }
</style>
