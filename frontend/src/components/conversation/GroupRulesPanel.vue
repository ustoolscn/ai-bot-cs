<template>
  <section v-loading="loading" class="panel">
    <div class="panel-head">
      <div><h2>群规则</h2><p>机器人按这些规则自动处理入群申请和群消息。QQ 要求机器人是群管理员才能审批、禁言和撤回普通成员的发言，撤回时限为 2 分钟。</p></div>
    </div>
    <div class="subsection" style="border-top: 0">
      <div class="subsection-head"><div><h3>入群自动审批</h3><p>收到入群申请时，优先检查精确口令；未配置口令或未命中时，使用判断模型按审核规则判断是否通过。需要订阅 QQ 群成员事件。</p></div></div>
      <el-form label-position="top">
        <el-form-item label="AI 入群审核规则">
          <el-input v-model="form.joinRule" type="textarea" :rows="3" maxlength="2000" placeholder="留空表示不启用 AI 入群审核。例如：说明来意、提供产品订单号或与当前技术主题相关即可通过；纯广告、乱码或空白敷衍不通过。" />
        </el-form-item>
        <div class="form-grid">
          <el-form-item label="精确口令（可选）">
            <el-input v-model="form.joinAnswer" maxlength="200" placeholder="完全匹配时直接通过，无需调用判断模型，例如：活动报名口令" />
          </el-form-item>
          <el-form-item label="不符合规则时的处理">
            <el-radio-group v-model="form.joinRejectAction">
              <el-radio value="ignore">不处理（放着留待管理员手动审批）</el-radio>
              <el-radio value="decline">自动拒绝申请</el-radio>
            </el-radio-group>
          </el-form-item>
        </div>
        <el-form-item v-if="form.joinRejectAction === 'decline'" label="拒绝时回复内容" style="margin-bottom: 0">
          <el-input v-model="form.joinRejectReason" maxlength="200" placeholder="选填，将作为拒绝理由回复给申请人，例如：请填写有效订单号或说明来意后再申请" />
        </el-form-item>
      </el-form>

      <div class="join-test-box">
        <div class="join-test-head">
          <div>
            <strong>主动测试入群规则</strong>
            <span>使用上方当前填写的规则进行模拟测试（无需先保存），不会影响真实入群审批或写入处理记录。</span>
          </div>
          <el-button size="small" link type="primary" @click="showAdvancedSample = !showAdvancedSample">
            {{ showAdvancedSample ? '收起更多字段' : '展开入群问答 / 来源字段' }}
          </el-button>
        </div>

        <el-form label-position="top" class="join-test-form">
          <div class="form-grid">
            <el-form-item label="模拟验证消息（verify_message）">
              <el-input v-model="testSample.verifyMessage" type="textarea" :rows="2" maxlength="500" placeholder="假设用户提交的验证消息，例如：已购买年度会员，订单号 20261130" />
            </el-form-item>
            <el-form-item label="申请人昵称（可选）">
              <el-input v-model="testSample.username" maxlength="80" placeholder="例如：新同学" />
            </el-form-item>
          </div>

          <div v-if="showAdvancedSample" class="join-test-advanced">
            <div class="form-grid">
              <el-form-item label="申请来源（可选）">
                <el-input v-model="testSample.applySource" maxlength="80" placeholder="例如：群号搜索 / 链接加入" />
              </el-form-item>
              <el-form-item label="邀请人（可选）">
                <el-input v-model="testSample.invitedBy" maxlength="80" placeholder="例如：老群友" />
              </el-form-item>
            </div>
            <div class="join-qa-head">
              <span>入群问答（review_qa_list，可选）</span>
              <el-button size="small" @click="addSampleQA">+ 添加一组问答</el-button>
            </div>
            <div v-for="(qa, idx) in testSample.qaList" :key="idx" class="join-qa-row">
              <el-input v-model="qa.question" placeholder="入群问题（如：从哪里了解到本群？）" />
              <el-input v-model="qa.answer" placeholder="用户回答（如：官网文档）" />
              <el-button link type="danger" @click="removeSampleQA(idx)">删除</el-button>
            </div>
          </div>

          <div class="join-test-actions">
            <el-button type="primary" plain :loading="testingJoin" @click="runJoinTest">测试当前规则</el-button>
            <el-button :disabled="testingJoin" @click="clearJoinTest">清空输入</el-button>
          </div>
        </el-form>

        <div v-if="testResult" class="join-test-result" :class="`is-${testResult.decision}`">
          <div class="join-test-result-head">
            <span class="pill" :class="decisionTone(testResult.decision)">{{ decisionLabel(testResult.decision) }}</span>
            <span class="join-test-tag">{{ matchedByLabel(testResult.matchedBy) }}</span>
            <span v-if="testResult.model" class="join-test-meta">模型：{{ testResult.model }}</span>
            <span v-if="testResult.latencyMs > 0" class="join-test-meta">{{ testResult.latencyMs }}ms</span>
          </div>
          <p class="join-test-reason">{{ testResult.reason }}</p>
          <p v-if="testResult.decision === 'decline' && testResult.rejectReply" class="join-test-reply">预计拒绝回复：{{ testResult.rejectReply }}</p>
        </div>

        <div v-if="testHistory.length > 1" class="join-test-history">
          <strong>最近测试对比</strong>
          <div v-for="(item, idx) in testHistory" :key="idx" class="join-test-history-item">
            <span class="pill" :class="decisionTone(item.result.decision)">{{ decisionLabel(item.result.decision) }}</span>
            <span class="join-test-history-input">{{ item.summary }}</span>
            <span class="join-test-history-reason">{{ item.result.reason }}</span>
          </div>
        </div>
      </div>
    </div>
    <div class="subsection">
      <div class="setting-row" style="padding: 0">
        <div><strong>发言审核</strong><span>审核收到的群消息，命中后按下面的方式处理</span></div>
        <el-switch v-model="form.enabled" aria-label="发言审核" />
      </div>
      <el-form v-if="form.enabled" label-position="top" style="margin-top: 16px">
        <div class="form-grid">
          <el-form-item label="违规关键词（每行一个）"><el-input v-model="form.keywords" type="textarea" :rows="4" placeholder="发言包含任一关键词即命中" /></el-form-item>
          <el-form-item label="由 AI 判断的违规意图"><el-input v-model="form.intent" type="textarea" :rows="4" placeholder="例如：推广其他中转站、引导群友私聊购买服务。正常咨询或举报广告可以放行。" /></el-form-item>
        </div>
        <p class="form-tip" style="margin: -8px 0 16px">没有命中关键词时，判断模型会按意图审核文字和图片，包括只发图片的消息。请为接待客服选择支持看图的判断模型。</p>
        <el-form-item label="命中后的处理" style="margin-bottom: 0">
          <div class="fact-row" style="align-items: center">
            <el-checkbox v-model="form.retract">撤回消息</el-checkbox>
            <el-checkbox v-model="form.block">加入本群黑名单</el-checkbox>
            <span>禁言 <el-input-number v-model="form.muteMinutes" :min="0" :max="43200" :precision="0" size="small" style="width: 120px; margin: 0 6px" /> 分钟（0 表示不禁言）</span>
          </div>
        </el-form-item>
      </el-form>
    </div>
    <div class="panel-foot">
      <span class="note">{{ dirty ? '有未保存的修改' : '规则已是最新' }}</span>
      <el-button :disabled="!dirty" @click="reset">放弃修改</el-button>
      <el-button type="primary" :disabled="loading || !dirty" :loading="saving" @click="save">保存群规则</el-button>
    </div>
  </section>

  <section class="panel">
    <div class="panel-head">
      <div><h2>处理记录</h2><p>最近按群规则执行的入群审批、撤回、禁言和拉黑。</p></div>
      <el-button :icon="Refresh" @click="loadActions">刷新</el-button>
    </div>
    <el-table :data="actions" max-height="480" empty-text="还没有处理记录">
      <el-table-column label="操作" width="150"><template #default="{ row }">{{ labels[row.kind] || row.kind }}</template></el-table-column>
      <el-table-column label="结果" width="110"><template #default="{ row }"><span class="pill" :class="toneOf(row.status)">{{ labels[row.status] || row.status }}</span></template></el-table-column>
      <el-table-column label="原因" min-width="220"><template #default="{ row }"><div class="stacked-cell"><strong>{{ $at(row.reason) || '—' }}</strong><span v-if="row.detail">{{ $at(row.detail) }}</span></div></template></el-table-column>
      <el-table-column label="成员" width="180"><template #default="{ row }"><span class="mono">{{ row.userId }}</span></template></el-table-column>
      <el-table-column label="时间" width="150"><template #default="{ row }">{{ formatTime(row.createdAt) }}</template></el-table-column>
    </el-table>
  </section>
</template>

<script setup lang="ts">
import { useAdminEvents } from '@/composables/useAdminEvents'
import { computed, onMounted, ref } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { request } from '@/api/client'
import { formatTime } from '@/api/agent'

const props = defineProps<{ conversationId: string }>()
const url = '/conversations/' + props.conversationId + '/guard'
type Rules = { enabled: boolean; keywords: string; intent: string; muteMinutes: number; retract: boolean; block: boolean; joinAnswer: string; joinRule: string; joinRejectAction: 'ignore' | 'decline'; joinRejectReason: string }
type JoinQA = { question: string; answer: string }
type JoinTestResult = { decision: 'approve' | 'decline' | 'ignore' | 'disabled' | string; approved: boolean; matchedBy: 'exact_answer' | 'ai_rule' | 'none' | string; reason: string; aiReason?: string; rejectReply?: string; model?: string; latencyMs: number }
const defaultRules = (): Rules => ({ enabled: false, keywords: '', intent: '', muteMinutes: 0, retract: false, block: false, joinAnswer: '', joinRule: '', joinRejectAction: 'ignore', joinRejectReason: '' })
const form = ref<Rules>(defaultRules())
const snapshot = ref(JSON.stringify(form.value))
const dirty = computed(() => JSON.stringify(form.value) !== snapshot.value)
const actions = ref<Array<{ kind: string; status: string; userId: string; reason: string; detail: string; createdAt: string }>>([])
const loading = ref(true)
const saving = ref(false)
const showAdvancedSample = ref(false)
const testingJoin = ref(false)
const testSample = ref<{ verifyMessage: string; username: string; applySource: string; invitedBy: string; qaList: JoinQA[] }>({
  verifyMessage: '', username: '', applySource: '', invitedBy: '', qaList: [],
})
const testResult = ref<JoinTestResult | null>(null)
const testHistory = ref<Array<{ summary: string; result: JoinTestResult }>>([])

function addSampleQA() { testSample.value.qaList.push({ question: '', answer: '' }) }
function removeSampleQA(index: number) { testSample.value.qaList.splice(index, 1) }
function clearJoinTest() {
  testSample.value = { verifyMessage: '', username: '', applySource: '', invitedBy: '', qaList: [] }
  testResult.value = null
}
function decisionLabel(d: string) {
  return ({ approve: '符合规则 · 将自动通过', decline: '不符合规则 · 将自动拒绝', ignore: '不符合规则 · 留待人工审批', disabled: '未启用自动审批' })[d] || d
}
function decisionTone(d: string) { return d === 'approve' ? 'good' : d === 'decline' ? 'bad' : d === 'ignore' ? 'busy' : 'idle' }
function matchedByLabel(m: string) {
  return ({ exact_answer: '精确口令判定', ai_rule: 'AI 规则判断', none: '未命中规则' })[m] || m
}
async function runJoinTest() {
  testingJoin.value = true
  try {
    const qaList = testSample.value.qaList.map(q => ({ question: q.question.trim(), answer: q.answer.trim() })).filter(q => q.question || q.answer)
    const sample = {
      verifyMessage: testSample.value.verifyMessage.trim(),
      username: testSample.value.username.trim(),
      applySource: testSample.value.applySource.trim(),
      invitedBy: testSample.value.invitedBy.trim(),
      qaList,
    }
    const res = await request<JoinTestResult>({
      url: url + '/join-test',
      method: 'POST',
      data: {
        policy: {
          joinAnswer: form.value.joinAnswer,
          joinRule: form.value.joinRule,
          joinRejectAction: form.value.joinRejectAction,
          joinRejectReason: form.value.joinRejectReason,
        },
        sample,
      },
      timeout: 45000,
    })
    testResult.value = res
    const parts = [sample.username && `昵称:${sample.username}`, sample.verifyMessage && `验证:${sample.verifyMessage}`, ...qaList.map(q => `${q.question || '问'}:${q.answer || '空'}`)].filter(Boolean)
    testHistory.value = [{ summary: parts.join(' · ') || '（空白申请）', result: res }, ...testHistory.value].slice(0, 5)
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '入群规则测试失败')
  } finally {
    testingJoin.value = false
  }
}
const labels: Record<string, string> = { approve: '通过入群申请', decline: '拒绝入群申请', join_ignore: '入群暂不处理', join_review: '入群 AI 审核', retract: '撤回消息', mute: '禁言', block: '加入黑名单', review: 'AI 审核', done: '成功', failed: '失败', expired: '已过期', pending: '等待处理', processing: '处理中', skipped: '已跳过', unknown: '待核实' }
function toneOf(status: string) { return status === 'done' ? 'good' : status === 'failed' ? 'bad' : status === 'pending' || status === 'processing' ? 'busy' : 'idle' }
function apply(value: Partial<Rules>) {
  const normalized: Rules = {
    ...defaultRules(),
    ...value,
    joinAnswer: value.joinAnswer || '',
    joinRule: value.joinRule || '',
    joinRejectAction: value.joinRejectAction === 'decline' ? 'decline' : 'ignore',
    joinRejectReason: value.joinRejectReason || '',
  }
  form.value = normalized
  snapshot.value = JSON.stringify(normalized)
}
function reset() { form.value = JSON.parse(snapshot.value) }

async function loadActions() {
  try { actions.value = await request({ url: url + '/actions' }) } catch (e) { ElMessage.error(e instanceof Error ? e.message : '处理记录加载失败') }
}
async function load() {
  loading.value = true
  try { apply(await request<Rules>({ url })); await loadActions() }
  catch (e) { ElMessage.error(e instanceof Error ? e.message : '群规则加载失败') }
  finally { loading.value = false }
}
async function save() {
  saving.value = true
  try { apply(await request<Rules>({ url, method: 'PUT', data: form.value })); ElMessage.success('群规则已保存') }
  catch (e) { ElMessage.error(e instanceof Error ? e.message : '保存失败') }
  finally { saving.value = false }
}
onMounted(load)
useAdminEvents(['group_guard_actions', 'group_reviews', 'agent_jobs'], loadActions)
</script>

<style scoped>
.join-test-box {
  margin-top: 16px;
  padding: 14px 16px;
  border: 1px dashed var(--line-strong, var(--line));
  border-radius: var(--radius-sm);
  background: var(--surface-2);
}
.join-test-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}
.join-test-head strong {
  display: block;
  font-size: 13.5px;
  color: var(--text);
}
.join-test-head span {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: var(--muted);
}
.join-test-advanced {
  margin-bottom: 12px;
}
.join-qa-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 12.5px;
  color: var(--text-2);
}
.join-qa-row {
  display: grid;
  grid-template-columns: 1fr 1fr auto;
  gap: 8px;
  align-items: center;
  margin-bottom: 8px;
}
.join-test-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.join-test-result {
  margin-top: 12px;
  padding: 12px 14px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--surface);
}
.join-test-result.is-approve { border-color: rgba(16, 185, 129, 0.4); }
.join-test-result.is-decline { border-color: rgba(239, 68, 68, 0.4); }
.join-test-result.is-ignore { border-color: rgba(245, 158, 11, 0.4); }
.join-test-result-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
}
.join-test-tag {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--surface-3);
  color: var(--text-2);
  font-size: 11.5px;
}
.join-test-meta {
  font-size: 12px;
  color: var(--muted);
}
.join-test-reason {
  margin: 0;
  font-size: 13px;
  line-height: 1.55;
  color: var(--text);
}
.join-test-reply {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--text-2);
}
.join-test-history {
  margin-top: 12px;
  padding-top: 10px;
  border-top: 1px solid var(--line);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.join-test-history > strong {
  font-size: 12px;
  color: var(--muted);
}
.join-test-history-item {
  display: grid;
  grid-template-columns: auto minmax(120px, 1fr) 1.4fr;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.join-test-history-input {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text);
}
.join-test-history-reason {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--muted);
}
</style>
