import type { AlertItem, Bot, ChatItem, ChatPage, Conversation, KnowledgeBase, MessageRecord, CostSummary, ModelProfile, SystemOverview } from '@/types'
import type { Memory, MemoryMember, UserProfile } from '@/api/agent'

export const mockBots: Bot[] = [
  { id: 'bot-qq-service', name: '客服小Q', appId: '102*******31', status: 'online', enabled: true, callbackPath: '/callbacks/qq/bot-qq-service', callbackUrl: 'https://bot.example.com/callbacks/qq/bot-qq-service', lastEventAt: '刚刚' },
  { id: 'bot-knowledge', name: '知识助手', appId: '102*******86', status: 'online', enabled: true, callbackPath: '/callbacks/qq/bot-knowledge', callbackUrl: 'https://bot.example.com/callbacks/qq/bot-knowledge', lastEventAt: '2 分钟前' },
  { id: 'bot-campaign', name: '活动小助手', appId: '102*******12', status: 'warning', enabled: true, callbackPath: '/callbacks/qq/bot-campaign', callbackUrl: 'https://bot.example.com/callbacks/qq/bot-campaign', lastEventAt: '18 分钟前' },
]

export const mockModels: ModelProfile[] = [
  { id: 'chat-qwen-plus', name: '通用对话模型', kind: 'chat', provider: 'compatible', model: 'qwen-plus', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', maskedKey: 'sk-••••••••7K2A', status: 'online', latency: 720, webSearchMode: 'qwen', reasoningEffort: 'default', extraBody: {} },
  { id: 'chat-qwen-max', name: '高质量对话模型', kind: 'chat', provider: 'compatible', model: 'qwen-max', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', maskedKey: 'sk-••••••••9M4P', status: 'online', latency: 930, webSearchMode: 'disabled', reasoningEffort: 'default', extraBody: {} },
  { id: 'decision-jev', name: 'TypeSafe · jev-latest', kind: 'decision', provider: 'typesafe', model: 'jev-latest', baseUrl: 'https://api.typesafe.ai/v1', maskedKey: 'ts-••••••••3QF1', status: 'online', latency: 120, webSearchMode: 'disabled', reasoningEffort: 'default', extraBody: {} },
  { id: 'embedding-v3', name: '知识向量模型', kind: 'embedding', provider: 'compatible', model: 'text-embedding-v3', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', maskedKey: 'sk-••••••••2H8N', status: 'online', latency: 180, dimension: 1024, webSearchMode: 'disabled', reasoningEffort: 'default', extraBody: {} },
]

export const mockConversations: Conversation[] = [
  { id: 'group-1001', botId: 'bot-qq-service', platformId: 'qq-group-1001', botName: '客服小Q', name: '产品运营交流群', lastMessage: { content: '有人知道新出的绘图模型怎么调用吗', senderName: '林晓', direction: 'inbound', at: new Date(Date.now() - 48 * 60000).toISOString() }, platform: 'QQ', type: 'group', triggerMode: 'mention_only', messageCount: 12842, memberCount: 486, hasFullMessageEvents: true, contextLimit: 20, knowledgeBaseNames: ['产品手册库', '常见问题库'], knowledgeBaseIds: ['kb-products', 'kb-faq'], chatProfileId: 'chat-qwen-plus', systemPrompt: '你是群内的 AI 助手，请根据知识库准确、简洁地回答问题。', lastActiveAt: '刚刚', enabled: true },
  { id: 'group-1002', botId: 'bot-knowledge', platformId: 'qq-group-1002', botName: '知识助手', name: '售后服务群', lastMessage: { content: '您好，已经帮您查到了，是支付渠道延迟，5 分钟内会到账。', senderName: '阿杰', direction: 'outbound', at: new Date(Date.now() - 2 * 60000).toISOString() }, platform: 'QQ', type: 'group', triggerMode: 'mention_only', messageCount: 8631, memberCount: 238, hasFullMessageEvents: false, contextLimit: 20, knowledgeBaseNames: ['售后知识库'], knowledgeBaseIds: ['kb-after-sale'], chatProfileId: 'chat-qwen-max', systemPrompt: '你是售后服务助手，请优先依据售后知识库回答。', lastActiveAt: '1 分钟前', enabled: true },
  { id: 'group-1003', botId: 'bot-campaign', platformId: 'qq-group-1003', botName: '活动小助手', name: '夏季活动执行群', platform: 'QQ', type: 'group', triggerMode: 'mention_only', messageCount: 3210, memberCount: 92, hasFullMessageEvents: true, contextLimit: 12, knowledgeBaseNames: ['活动文案库'], knowledgeBaseIds: ['kb-campaign'], chatProfileId: 'chat-qwen-plus', systemPrompt: '你是活动执行助手，请使用简洁、明确的活动话术。', lastActiveAt: '12 分钟前', enabled: true },
  { id: 'c2c-88', botId: 'bot-qq-service', platformId: 'qq-user-88', botName: '客服小Q', name: '用户 8G7X', platform: 'QQ', type: 'c2c', triggerMode: 'always', messageCount: 46, memberCount: 1, hasFullMessageEvents: true, contextLimit: 20, knowledgeBaseNames: ['常见问题库'], knowledgeBaseIds: ['kb-faq'], chatProfileId: 'chat-qwen-plus', systemPrompt: '你是私聊智能助手，请准确回答用户问题。', lastActiveAt: '18 分钟前', enabled: true },
]

export const mockMessages: MessageRecord[] = [
  { id: 'msg-h01', time: '2025-05-20 15:25:02', botName: '客服小Q', conversationName: '售后服务群', sender: '周周', question: '@客服小Q 充值 200 还没到账，找人工', answer: '已为您转接人工客服，请稍等。\n【人工客服】已为您补发，请刷新后查看。', eventType: 'GROUP_AT_MESSAGE_CREATE', model: 'qwen-plus', status: 'pending', latency: 1200, tokens: 380, inputTokens: 320, outputTokens: 60, knowledgeHits: 0, deliveryStatus: 'success', contextLatency: 80, retrievalLatency: 0, modelLatency: 900, deliveryLatency: 220, traceId: 'msg-h01', attachments: [], answerAttachments: [], handoffStatus: 'human_processing', ticketNumber: '123', humanRepliedBy: '小李', humanRepliedAt: '2025-05-20 15:31:40', humanReplyContent: '【人工客服】已为您补发，请刷新后查看。', humanDeliveryStatus: 'sent' },
  { id: 'msg-h02', time: '2025-05-20 15:24:50', botName: '客服小Q', conversationName: '产品运营交流群', sender: '小川', question: '@客服小Q 发票抬头开错了怎么改', answer: '已为您转接人工客服，请稍等。', eventType: 'GROUP_AT_MESSAGE_CREATE', model: 'qwen-plus', status: 'pending', latency: 1100, tokens: 300, inputTokens: 260, outputTokens: 40, knowledgeHits: 1, deliveryStatus: 'success', contextLatency: 70, retrievalLatency: 150, modelLatency: 700, deliveryLatency: 180, traceId: 'msg-h02', attachments: [], answerAttachments: [], handoffStatus: 'waiting_human', ticketNumber: '124', humanDeliveryStatus: null },
  { id: 'msg-m01', time: '2025-05-20 15:24:29', botName: '客服小Q', conversationName: '产品运营交流群', sender: '林晓', question: '在吗', answer: '', eventType: 'GROUP_AT_MESSAGE_CREATE', model: '未调用', status: 'merged', latency: 0, tokens: 0, inputTokens: 0, outputTokens: 0, knowledgeHits: 0, deliveryStatus: 'merged', contextLatency: 0, retrievalLatency: 0, modelLatency: 0, deliveryLatency: 0, traceId: 'msg-m01', attachments: [], answerAttachments: [] },
  { id: 'msg-001', time: '2025-05-20 15:24:31', botName: '客服小Q', conversationName: '产品运营交流群', botId: 'bot-1', conversationId: 'conv-1', conversationType: 'group', senderId: 'member-linxiao', senderBlockedIds: [], sender: '林晓', question: '@客服小Q 怎么申请七天无理由退款？', answer: '您可以在订单详情中发起退款申请，商品需保持完好。具体步骤如下…', eventType: 'GROUP_AT_MESSAGE_CREATE', model: 'qwen-plus', status: 'success', latency: 1750, tokens: 842, inputTokens: 720, outputTokens: 122, knowledgeHits: 5, deliveryStatus: 'success', contextLatency: 210, retrievalLatency: 320, modelLatency: 820, deliveryLatency: 280, traceId: 'tr_01JVC8P7Q2A', attachments: [], answerAttachments: [] },
  { id: 'msg-002', time: '2025-05-20 15:24:28', botName: '客服小Q', conversationName: '售后服务群', botId: 'bot-1', conversationId: 'conv-2', conversationType: 'group', senderId: 'member-zhouzhou', senderBlockedIds: ['blk-1'], sender: '周周', question: '@客服小Q 保修期是多久？', answer: '根据售后政策，主机提供一年有限保修服务。', eventType: 'GROUP_AT_MESSAGE_CREATE', model: 'qwen-plus', status: 'success', latency: 1390, tokens: 516, inputTokens: 450, outputTokens: 66, knowledgeHits: 3, deliveryStatus: 'success', contextLatency: 180, retrievalLatency: 210, modelLatency: 690, deliveryLatency: 210, traceId: 'tr_01JVC8NX8KQ', attachments: [], answerAttachments: [] },
  { id: 'msg-003', time: '2025-05-20 15:24:24', botName: '知识助手', conversationName: '产品运营交流群', sender: '小川', question: '@知识助手 企业版支持哪些权限？', answer: '企业版支持角色权限、审计日志、知识隔离等功能。', eventType: 'GROUP_AT_MESSAGE_CREATE', model: 'qwen-max', status: 'success', latency: 1980, tokens: 1032, inputTokens: 910, outputTokens: 122, knowledgeHits: 8, deliveryStatus: 'success', contextLatency: 190, retrievalLatency: 450, modelLatency: 930, deliveryLatency: 300, traceId: 'tr_01JVC8K16MY', attachments: [], answerAttachments: [] },
  { id: 'msg-004', time: '2025-05-20 15:24:21', botName: '客服小Q', conversationName: '售后服务群', sender: 'Miya', question: '@客服小Q 帮我查询订单', answer: '', eventType: 'GROUP_AT_MESSAGE_CREATE', model: '未调用', status: 'failed', latency: 5510, tokens: 0, inputTokens: 0, outputTokens: 0, knowledgeHits: 1, deliveryStatus: 'failed', contextLatency: 205, retrievalLatency: 5200, modelLatency: 0, deliveryLatency: 0, traceId: 'tr_01JVC8G0A19', attachments: [], answerAttachments: [] },
]

export const mockKnowledgeBases: KnowledgeBase[] = [
  { id: 'kb-products', name: '产品手册库', description: '产品能力、使用说明与版本差异', scope: 'global', documents: 24, chunks: 1680, progress: 92, status: 'processing', model: 'text-embedding-v3', updatedAt: '5 分钟前', documentList: [
    { id: 'doc-1', name: 'AI Bot Hub 产品手册.md', type: 'MD', size: '2.4 MB', chunks: 428, status: 'success', updatedAt: '今天 14:32' },
    { id: 'doc-2', name: '企业版功能说明.txt', type: 'TXT', size: '620 KB', chunks: 116, status: 'success', updatedAt: '今天 11:06' },
  ] },
  { id: 'kb-after-sale', name: '售后知识库', description: '退款、换货、保修与服务流程', scope: 'bot', documents: 15, chunks: 940, progress: 67, status: 'processing', model: 'text-embedding-v3', updatedAt: '12 分钟前', documentList: [] },
  { id: 'kb-campaign', name: '活动文案库', description: '营销活动规则和标准话术', scope: 'conversation', documents: 8, chunks: 326, progress: 45, status: 'processing', model: 'text-embedding-v3', updatedAt: '18 分钟前', documentList: [] },
  { id: 'kb-faq', name: '常见问题库', description: '高频用户问题与标准答案', scope: 'global', documents: 32, chunks: 2184, progress: 100, status: 'success', model: 'text-embedding-v3', updatedAt: '1 小时前', documentList: [] },
]

const alerts: AlertItem[] = [
  { id: 'a1', level: 'critical', time: '05-20 15:24:21', bot: '客服小Q', content: '入口处理失败：知识检索超时（耗时 5.20s，超过阈值 5.00s）', impact: '消息未生成回复', recovered: false, kind: 'inbox', messageId: 'msg-001', detail: 'context deadline exceeded' },
  { id: 'a2', level: 'warning', time: '05-20 15:23:10', bot: '知识助手', content: '索引失败：文档解析错误（文件：产品更新日志_20250519.pdf）', impact: '部分问答受影响', recovered: false, kind: 'document', documentId: 'doc-1', knowledgeBaseId: 'kb-products' },
  { id: 'a3', level: 'warning', time: '05-20 15:21:05', bot: '活动小助手', content: '模型调用延迟升高（当前 P95：4.8s，阈值 4.0s）', impact: '响应时间增加', recovered: true },
  { id: 'a4', level: 'info', time: '05-20 15:18:42', bot: '客服小Q', content: '投递失败率升高（当前 3.1%，阈值 2.0%）', impact: '消息触达可能受影响', recovered: true },
]

export const mockOverview: SystemOverview = {
  active: [
    {
      id: 'a1',
      bot: '客服小Q',
      botId: 'bot-qq-service',
      conversation: '产品运营交流群',
      conversationId: 'group-1001',
      conversationType: 'group',
      sender: '小林',
      question: '<@E4F9A07C> claude sonnet 在 default 分组多少钱？',
      mentionNames: { E4F9A07C: '客服小Q' },
      stage: '模型生成 · 第 1 轮',
      elapsedMs: 2400,
      time: '15:24:36',
      knowledgeBaseIds: ['kb-products', 'kb-faq'],
      hitKnowledgeBases: [
        { id: 'kb-products', name: '产品手册库', hits: 3, sources: ['模型分组与计费.md'] },
        { id: 'kb-faq', name: '常见问题库', hits: 1, sources: ['Claude 调用定价说明'] },
      ],
      modelProfileId: 'chat-qwen-plus',
      modelName: 'Qwen Plus',
      timeline: {
        totalMs: null,
        stages: [
          { label: '接收', status: 'success', ms: 0 },
          { label: '接单检查', status: 'success', ms: 16, detail: '会话可接待' },
          { label: '判断是否回复', status: 'success', ms: 260, detail: '需要回复（help/平静）' },
          { label: '上下文构建', status: 'success', ms: 22, detail: '历史 8 条' },
          { label: '记忆召回', status: 'success', ms: 48, detail: '人物记忆 4 条，群情景 2 条 · 熟络' },
          { label: '知识库检索', status: 'success', ms: 310, detail: '查询 2 个知识库，召回 4 个片段（父块回溯 2）' },
          { label: '模型生成 · 第 1 轮', status: 'processing', ms: null, detail: 'qwen-plus' },
        ],
      },
    },
  ],
  messages24h: 23842,
  successRate: 95.1,
  triggeredCount: 23842,
  successfulCount: 22681,
  failedHandledCount: 1161,
  repliedCount: 18420,
  metrics: [
    { label: '总事件数', value: '23,842', trend: '18.6%', direction: 'up', good: false },
    { label: '成功处理', value: '22,681', sub: '(95.1%)', trend: '12.4%', direction: 'up', good: true },
    { label: '平均处理耗时', value: '1.28s', trend: '7.3%', direction: 'down', good: true },
    { label: '超时率（>5s）', value: '0.73%', trend: '0.28pp', direction: 'down', good: true },
    { label: '投递成功率', value: '98.6%', trend: '0.9pp', direction: 'up', good: true },
    { label: '触发会话数', value: '6,842', trend: '15.2%', direction: 'up', good: false },
  ],
  pipelines: [
    {
      id: 'msg-001',
      sender: '林晓',
      conversation: '产品运营交流群',
      conversationId: 'group-1001',
      botId: 'bot-qq-service',
      content: '怎么申请七天无理由退款？',
      time: '15:24:31',
      bot: '客服小Q',
      outcome: 'replied',
      eventMs: 120,
      contextMs: 210,
      retrieval: { status: 'success', ms: 320, hit: '3/5' },
      model: { status: 'success', ms: 820, name: 'Qwen Plus' },
      modelProfileId: 'chat-qwen-plus',
      knowledgeBaseIds: ['kb-products', 'kb-faq'],
      hitKnowledgeBases: [{ id: 'kb-products', name: '产品手册库', hits: 2, sources: ['售后规则.md'] }, { id: 'kb-faq', name: '常见问题库', hits: 1, sources: ['退款流程说明'] }],
      delivery: { status: 'success', ms: 280 },
      totalMs: 1750,
      timeline: {
        totalMs: 1750,
        stages: [
          { label: '接收', status: 'success', ms: 0 },
          { label: '接单检查', status: 'success', ms: 18, detail: '会话可接待' },
          { label: '判断是否回复', status: 'success', ms: 210, detail: '需要回复' },
          { label: '上下文构建', status: 'success', ms: 24, detail: '历史 6 条' },
          { label: '情绪与意图感知', status: 'success', ms: 190, detail: '平静 · help · 退款申请' },
          { label: '记忆召回', status: 'success', ms: 42, detail: '人物记忆 3 条，群情景 1 条 · 熟络' },
          { label: '知识库检索', status: 'success', ms: 320, detail: '查询 2 个知识库，召回 3 个片段（父块回溯 2）' },
          { label: '模型生成 · 第 1 轮', status: 'success', ms: 820, detail: 'qwen-plus' },
          { label: '回复整理与分段', status: 'success', ms: 12, detail: '生成 1 段回复' },
          { label: '投递第 1 段', status: 'success', ms: 114 },
        ],
      },
    },
    { id: 'p2', sender: '阿杰', conversation: '售后服务群', conversationId: 'group-1002', botId: 'bot-knowledge', content: '保修期是多久？', time: '15:24:28', bot: '知识助手', outcome: 'replied', eventMs: 98, contextMs: 180, retrieval: { status: 'success', ms: 210, hit: '3/3' }, model: { status: 'success', ms: 690, name: 'Qwen Max' }, modelProfileId: 'chat-qwen-max', knowledgeBaseIds: ['kb-after-sale'], hitKnowledgeBases: [{ id: 'kb-after-sale', name: '售后知识库', hits: 3, sources: ['硬件质保条款.pdf'] }], delivery: { status: 'success', ms: 210 }, totalMs: 1390 },
    { id: 'p3', sender: 'Mia', conversation: '产品运营交流群', conversationId: 'group-1001', botId: 'bot-qq-service', content: '企业版支持哪些权限？', time: '15:24:24', bot: '客服小Q', outcome: 'replied', eventMs: 110, contextMs: 190, retrieval: { status: 'success', ms: 450, hit: '6/8' }, model: { status: 'success', ms: 930, name: 'Qwen Plus' }, modelProfileId: 'chat-qwen-plus', knowledgeBaseIds: ['kb-products'], hitKnowledgeBases: [{ id: 'kb-products', name: '产品手册库', hits: 4, sources: ['企业版权限清单.md'] }], delivery: { status: 'success', ms: 300 }, totalMs: 1980 },
    { id: 'p4', sender: '周周', conversation: '售后服务群', conversationId: 'group-1002', botId: 'bot-knowledge', content: '<@E4F9A07C> 帮我查询订单', mentionNames: { E4F9A07C: '知识助手' }, time: '15:24:21', bot: '知识助手', outcome: 'failed', eventMs: 103, contextMs: 205, retrieval: { status: 'warning', ms: 5200, hit: '1/10' }, model: { status: 'pending' }, delivery: { status: 'failed' }, totalMs: 5510 },
    { id: 'p5', sender: '小川', conversation: '夏季活动执行群', conversationId: 'group-1003', botId: 'bot-campaign', content: '活动奖品什么时候发？', time: '15:24:18', bot: '活动小助手', outcome: 'replied', eventMs: 95, contextMs: 160, retrieval: { status: 'success', ms: 180, hit: '2/2' }, model: { status: 'success', ms: 610, name: 'Qwen Plus' }, modelProfileId: 'chat-qwen-plus', knowledgeBaseIds: ['kb-campaign'], hitKnowledgeBases: [{ id: 'kb-campaign', name: '活动文案库', hits: 2, sources: ['夏季活动FAQ.docx'] }], delivery: { status: 'success', ms: 200 }, totalMs: 1250 },
    { id: 'p6', sender: '林晓', conversation: '产品运营交流群', conversationId: 'group-1001', botId: 'bot-qq-service', content: '发票在哪里申请', time: '15:24:15', bot: '客服小Q', outcome: 'replied', eventMs: 101, contextMs: 220, retrieval: { status: 'success', ms: 260, hit: '4/4' }, model: { status: 'success', ms: 720, name: 'Qwen Plus' }, modelProfileId: 'chat-qwen-plus', delivery: { status: 'success', ms: 230 }, totalMs: 1530 },
    { id: 'p7', conversation: '售后服务群', conversationId: 'group-1002', botId: 'bot-knowledge', content: '可以换绑手机号吗', time: '15:24:12', bot: '知识助手', outcome: 'replied', eventMs: 112, contextMs: 210, retrieval: { status: 'warning', ms: 300, hit: '2/5' }, model: { status: 'success', ms: 800, name: 'Qwen Max' }, modelProfileId: 'chat-qwen-max', delivery: { status: 'success', ms: 260 }, totalMs: 1680 },
    { id: 'p8', conversation: '用户 8G7X', conversationId: 'c2c-88', botId: 'bot-qq-service', content: '充值多久到账', time: '15:24:09', bot: '客服小Q', outcome: 'replied', eventMs: 97, contextMs: 170, retrieval: { status: 'success', ms: 190, hit: '3/3' }, model: { status: 'success', ms: 660, name: 'Qwen Plus' }, modelProfileId: 'chat-qwen-plus', delivery: { status: 'success', ms: 220 }, totalMs: 1340 },
  ],
  alerts,
  stageAverages: [],
  knowledge: { entries: 128, progress: 78.6, total: 24, completed: 15, indexing: 6, failed: 1, pending: 2, queues: [
    { name: '产品手册库', progress: 92, eta: '5 分钟后' }, { name: '售后知识库', progress: 67, eta: '12 分钟后' }, { name: '活动文案库', progress: 45, eta: '18 分钟后' }, { name: '常见问题库', progress: 38, eta: '21 分钟后' }, { name: '行业资料库', progress: 22, eta: '32 分钟后' }, { name: '历史对话库', progress: 15, eta: '47 分钟后' },
  ] },
  queues: { inbox: 3, outbox: 1, knowledge: 6, failed: 2 },
  topology: {
    bots: [
      { id: 'bot-qq-service', name: '客服小Q', enabled: true, status: 'online', conversationCount: 2, messages24h: 12888, activeCount: 1 },
      { id: 'bot-knowledge', name: '知识助手', enabled: true, status: 'online', conversationCount: 1, messages24h: 8631, activeCount: 0 },
      { id: 'bot-campaign', name: '活动小助手', enabled: true, status: 'online', conversationCount: 1, messages24h: 3210, activeCount: 0 },
    ],
    conversations: [
      { id: 'group-1001', botId: 'bot-qq-service', name: '产品运营交流群', type: 'group', enabled: true, triggerMode: 'smart', knowledgeBaseIds: ['kb-products', 'kb-faq'], chatProfileId: 'chat-qwen-plus', messages24h: 12842 },
      { id: 'c2c-88', botId: 'bot-qq-service', name: '用户 8G7X', type: 'private', enabled: true, triggerMode: 'always', knowledgeBaseIds: ['kb-faq'], chatProfileId: 'chat-qwen-plus', messages24h: 46 },
      { id: 'group-1002', botId: 'bot-knowledge', name: '售后服务群', type: 'group', enabled: true, triggerMode: 'smart', knowledgeBaseIds: ['kb-after-sale'], chatProfileId: 'chat-qwen-max', messages24h: 8631 },
      { id: 'group-1003', botId: 'bot-campaign', name: '夏季活动执行群', type: 'group', enabled: true, triggerMode: 'mention_only', knowledgeBaseIds: ['kb-campaign'], chatProfileId: 'chat-qwen-plus', messages24h: 3210 },
    ],
    knowledgeBases: [
      { id: 'kb-products', name: '产品手册库', documentCount: 8, entryCount: 42, chunkCount: 312, status: 'ready' },
      { id: 'kb-faq', name: '常见问题库', documentCount: 5, entryCount: 64, chunkCount: 198, status: 'ready' },
      { id: 'kb-after-sale', name: '售后知识库', documentCount: 6, entryCount: 14, chunkCount: 164, status: 'processing' },
      { id: 'kb-campaign', name: '活动文案库', documentCount: 5, entryCount: 8, chunkCount: 86, status: 'ready' },
    ],
    models: [
      { id: 'chat-qwen-plus', name: 'Qwen Plus', model: 'qwen-plus', provider: 'compatible', isDefault: true },
      { id: 'chat-qwen-max', name: 'Qwen Max', model: 'qwen-max', provider: 'compatible', isDefault: false },
    ],
    memory: { subjectCount: 186, memoryCount: 942, groupMemoryCount: 74 },
  },
  hourlyTrend: [
    { hour: '06:00', messages: 120, replied: 88, avgLatencyMs: 1120 },
    { hour: '07:00', messages: 190, replied: 142, avgLatencyMs: 1180 },
    { hour: '08:00', messages: 460, replied: 348, avgLatencyMs: 1240 },
    { hour: '09:00', messages: 980, replied: 760, avgLatencyMs: 1320 },
    { hour: '10:00', messages: 1420, replied: 1110, avgLatencyMs: 1390 },
    { hour: '11:00', messages: 1310, replied: 1020, avgLatencyMs: 1280 },
    { hour: '12:00', messages: 890, replied: 690, avgLatencyMs: 1150 },
    { hour: '13:00', messages: 1180, replied: 920, avgLatencyMs: 1210 },
    { hour: '14:00', messages: 1650, replied: 1320, avgLatencyMs: 1410 },
    { hour: '15:00', messages: 1840, replied: 1490, avgLatencyMs: 1290 },
    { hour: '16:00', messages: 1710, replied: 1380, avgLatencyMs: 1260 },
    { hour: '17:00', messages: 1520, replied: 1210, avgLatencyMs: 1220 },
  ],
}

export const mockProxies = [{ id: 'px-1', name: '香港线路', address: 'socks5://10.0.0.8:1080', username: '', hasPassword: false }, { id: 'px-2', name: '新加坡 HTTP', address: 'http://sg-proxy.internal:3128', username: 'bot', hasPassword: true }]
export const mockHumanOperators = [{ conversationId: 'c2c-1', userOpenId: 'B3F1A9C27D0E4F55A61C8E2D9B7F3A10', name: '小李', enabled: true }, { conversationId: 'c2c-2', userOpenId: '7E2C90D4A1B84C3FAE5D6B2C1F0E9A88', name: 'Miya', enabled: false }]

export const mockCosts: CostSummary = {
  today: 3.4821,
  total: 186.2093,
  byKind: [
    { kind: 'chat', cost: 152.31, inputTokens: 48_210_000, outputTokens: 3_920_000, images: 0 },
    { kind: 'embedding', cost: 6.8993, inputTokens: 13_798_600, outputTokens: 0, images: 0 },
    { kind: 'image', cost: 27, inputTokens: 0, outputTokens: 0, images: 135 },
  ],
  byConversation: [
    { id: 'c1', name: '产品交流 1 群', cost: 74.12 },
    { id: 'c2', name: '售后服务群', cost: 51.06 },
    { id: 'c3', name: '新用户答疑', cost: 30.4 },
    { id: 'knowledge-index', name: '知识库索引', cost: 5.62 },
    { id: 'system', name: '系统任务', cost: 2.1 },
  ],
  byBot: [
    { id: 'b1', name: '客服小助手', cost: 128.4 },
    { id: 'b2', name: '售后机器人', cost: 50.09 },
    { id: 'knowledge-index', name: '知识库索引', cost: 5.62 },
    { id: 'system', name: '系统任务', cost: 2.1 },
  ],
  unpricedModels: ['高质量对话模型'],
}

// 聊天界面的示例数据（后端未连接时使用）
const minutesAgo = (m: number) => new Date(Date.now() - m * 60000).toISOString()
export function mockChat(conversationId: string): ChatPage {
  const items: ChatItem[] = [
    { id: 'c1', direction: 'inbound', role: 'user', senderName: '林晓', content: '有人知道新出的绘图模型怎么调用吗', attachments: [], at: minutesAgo(48), messageId: 'msg-001' },
    { id: 'c2', direction: 'inbound', role: 'user', senderName: '小川', content: '<@bot-openid> 帮我画一只在键盘上睡觉的橘猫', mentionNames: { 'bot-openid': '客服小Q' }, attachments: [], at: minutesAgo(46), messageId: 'msg-002', quotable: true },
    { id: 'c3', direction: 'outbound', role: 'bot', content: '画好啦[OK]，橘猫已经在键盘上睡着了[睡]', attachments: [], at: minutesAgo(45), status: 'sent', replyToId: 'c2' },
    { id: 'c4', direction: 'outbound', role: 'bot', kind: 'welcome', content: '欢迎新成员 周周 加入本群', attachments: [], at: minutesAgo(20) },
    { id: 'c4b', direction: 'outbound', role: 'bot', kind: 'scheduled', content: '【今日资讯】绘图模型已支持 2K 输出，调用方式见：https://docs.example.com/guide/models/image-generation?lang=zh-CN&tab=pricing#section-2 。', attachments: [], at: minutesAgo(12), status: 'sent' },
    { id: 'c4c', direction: 'inbound', role: 'user', senderName: '林晓', content: '收到<faceType=1,faceId="13",ext="eyJ0ZXh0Ijoi5ZGy54mZIn0=">', attachments: [], at: minutesAgo(11), messageId: 'msg-003' },
    { id: 'c5', direction: 'inbound', role: 'user', senderName: '周周', content: '<@bot-openid> 充值 200 还没到账，找人工', mentionNames: { 'bot-openid': '客服小Q' }, attachments: [], at: minutesAgo(6), messageId: 'msg-h01', canReply: true, quotable: true },
    { id: 'c6', direction: 'outbound', role: 'bot', content: '已为您转接人工客服，请稍等。', attachments: [], at: minutesAgo(6), status: 'sent', replyToId: 'c5' },
    { id: 'c7', direction: 'outbound', role: 'human', senderName: '阿杰', content: '【人工客服】您好，已经帮您查到了，是支付渠道延迟，5 分钟内会到账。', attachments: [], at: minutesAgo(2), status: 'processing' },
  ]
  return { items: conversationId ? items : [], nextBefore: null }
}

export const mockMemoryDirectory: MemoryMember[] = [
  { botId: 'bot-qq-service', botName: '客服小Q', conversationId: 'group-1002', conversationName: '售后服务群', conversationType: 'group', userId: 'member-zhouzhou', displayName: '周周', count: 3 },
]
export const mockMemories: Memory[] = [
  { id: 'mem-1', botId: 'bot-qq-service', botName: '客服小Q', userId: 'member-zhouzhou', displayName: '周周', kind: 'issue', content: '多次反馈充值到账慢', hasEmbedding: true, confidence: 0.9, pinned: false, source: 'extracted', updatedAt: minutesAgo(60) },
  { id: 'mem-2', botId: 'bot-qq-service', botName: '客服小Q', userId: 'member-zhouzhou', displayName: '周周', kind: 'preference', content: '希望先给结论再给步骤', hasEmbedding: true, confidence: 0.8, pinned: true, source: 'tool', updatedAt: minutesAgo(300) },
]
export const mockProfile: UserProfile = {
  conversationId: 'group-1002', userId: 'member-zhouzhou', content: '独立开发者，用 Python 接入接口，关心到账速度和稳定性。', updatedAt: minutesAgo(30),
  persona: {
    summary: '着急上线的独立开发者，说话直接，技术熟练，最在意稳定和到账速度',
    observedTurns: 14, updatedAt: minutesAgo(30),
    bigFive: {
      openness: { score: 72, confidence: 0.6, evidence: '主动问新出的绘图模型怎么用' },
      conscientiousness: { score: 64, confidence: 0.5, evidence: '每次都附上订单号和截图' },
      extraversion: { score: 48, confidence: 0.3, evidence: '只在遇到问题时发言' },
      agreeableness: { score: 58, confidence: 0.5, evidence: '得到答复后会说谢谢' },
      stability: { score: 35, confidence: 0.7, evidence: '到账慢时连发三条催促' },
    },
    communication: {
      verbosity: { score: 22, confidence: 0.8, evidence: '消息大多不超过 20 个字' },
      formality: { score: 30, confidence: 0.6, evidence: '常用口语和缩写' },
      directness: { score: 84, confidence: 0.8, evidence: '开门见山直接说要人工' },
      patience: { score: 26, confidence: 0.7, evidence: '五分钟没回复就再次催促' },
      emotion: { score: 55, confidence: 0.4 },
      humor: null,
      decision: { score: 70, confidence: 0.5, evidence: '会要求给出具体到账时间' },
    },
    expertise: { score: 76, confidence: 0.7, evidence: '能看懂接口报错并贴出请求参数', domains: ['API 接入', 'Python'] },
    relationship: { satisfaction: { score: 42, confidence: 0.6, evidence: '两次反馈到账慢' }, trust: { score: 61, confidence: 0.5 }, mood: '着急', trend: 'down' },
    roles: ['独立开发者', '付费用户'],
    interests: ['绘图模型', '高并发通道'],
    habits: ['晚上 9 点后活跃', '喜欢发截图'],
    needs: ['充值尽快到账', '稳定的高并发通道'],
    avoid: ['不要发长篇大论', '不要让他反复等待'],
    tips: ['先给结论再给步骤', '主动告知预计时间'],
  },
}
