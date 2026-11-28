<template>
  <div ref="containerRef" class="cc-canvas-wrap">
    <!-- 3D → 2D 实时投影全息数据站铭牌 -->
    <div class="cc-tags-layer">
      <button
        v-for="tag in nodeTags"
        :key="tag.key"
        type="button"
        class="cc-node-tag"
        :class="[`tone-${tag.tone}`, { 'is-alert': tag.alert, 'is-active': tag.active }]"
        :style="{ transform: `translate3d(${tag.x}px, ${tag.y}px, 0) translate(-50%, -100%)`, opacity: tag.opacity }"
        @click="emit('selectNode', tag.key)"
      >
        <div class="cc-tag-head">
          <i class="cc-dot" />
          <span class="cc-tag-title">{{ tag.title }}</span>
          <em v-if="tag.active" class="cc-tag-live">ACTIVE</em>
        </div>
        <strong class="cc-tag-value">{{ tag.value }}</strong>
        <span class="cc-tag-sub">{{ tag.sub }}</span>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import { EffectComposer } from 'three/examples/jsm/postprocessing/EffectComposer.js'
import { RenderPass } from 'three/examples/jsm/postprocessing/RenderPass.js'
import { UnrealBloomPass } from 'three/examples/jsm/postprocessing/UnrealBloomPass.js'
import { OutputPass } from 'three/examples/jsm/postprocessing/OutputPass.js'
import type { CostSummary, SystemOverview } from '@/types'
import type { LearningStats } from '@/api/agent'

export type CommandNodeKey = 'intake' | 'memory' | 'knowledge' | 'pipeline' | 'delivery' | 'cost'

interface ProjectedTag {
  key: CommandNodeKey
  title: string
  value: string
  sub: string
  tone: 'cyan' | 'violet' | 'purple' | 'green' | 'sky' | 'amber'
  alert?: boolean
  active?: boolean
  x: number
  y: number
  opacity: number
}

const props = withDefaults(defineProps<{
  overview: SystemOverview
  stats: LearningStats | null
  cost: CostSummary | null
  avgTotal: number
  autoRotate?: boolean
  activeNode?: CommandNodeKey | null
}>(), {
  autoRotate: true,
  activeNode: null,
})

const emit = defineEmits<{
  selectNode: [key: CommandNodeKey]
}>()

const containerRef = ref<HTMLElement>()
const nodeTags = ref<ProjectedTag[]>([])

const busy = computed(() => props.overview.active.length > 0)
const alertCount = computed(() => props.overview.alerts.filter(a => !a.recovered).length)

const nodeConfigs = computed(() => {
  const moneyText = (v?: number | null) => v == null ? '—' : `¥${v >= 100 ? v.toFixed(0) : v.toFixed(2)}`
  const avgText = props.avgTotal > 0 ? `${(props.avgTotal / 1000).toFixed(1)}s` : '待采集'
  const msgCount = props.overview.messages24h ?? 0
  const inbox = props.overview.queues.inbox ?? 0
  const outbox = props.overview.queues.outbox ?? 0
  const failed = props.overview.queues.failed ?? 0
  const kbProgress = props.overview.knowledge.progress ?? 0
  const kbTotal = props.overview.knowledge.total ?? 0
  const activeStage = props.overview.active[0]?.stage || ''
  return [
    {
      key: 'intake' as CommandNodeKey,
      title: '消息接入网关',
      value: `${msgCount.toLocaleString()} 条`,
      sub: `排队 ${inbox} · 处理中 ${props.overview.active.length}`,
      tone: 'cyan' as const,
      alert: inbox > 20,
      angle: -Math.PI * 0.82,
      radius: 6.4,
      y: 1.25,
      color: 0x38bdf8,
    },
    {
      key: 'memory' as CommandNodeKey,
      title: '记忆与情绪星核',
      value: props.activeNode === 'memory' ? (activeStage || '召回感知中') : '双层认知就绪',
      sub: props.activeNode === 'memory' ? '跨会话身份与情绪匹配' : '人物记忆 · 群情景 · 情绪',
      tone: 'violet' as const,
      alert: false,
      angle: -Math.PI * 0.48,
      radius: 6.8,
      y: 2.25,
      color: 0xc084fc,
    },
    {
      key: 'pipeline' as CommandNodeKey,
      title: 'AI 推理引擎',
      value: busy.value ? `${props.overview.active.length} 任务并发` : avgText,
      sub: busy.value ? (activeStage || '神经通道高速运转') : '24h 平均响应耗时',
      tone: 'purple' as const,
      alert: false,
      angle: -Math.PI * 0.14,
      radius: 6.7,
      y: 1.45,
      color: 0x818cf8,
    },
    {
      key: 'knowledge' as CommandNodeKey,
      title: '三维知识宇宙',
      value: `${kbProgress}% 已索引`,
      sub: `${kbTotal} 文档 · ${props.overview.knowledge.entries ?? props.stats?.publishedEntries ?? 0} 问答`,
      tone: 'green' as const,
      alert: false,
      angle: Math.PI * 0.18,
      radius: 6.6,
      y: 0.95,
      color: 0x34d399,
    },
    {
      key: 'delivery' as CommandNodeKey,
      title: '响应投递链路',
      value: `${(props.overview.successRate ?? 0).toFixed(1)}% 成功率`,
      sub: failed > 0 ? `失败 ${failed} · 待发 ${outbox}` : `待发 ${outbox} · 通畅`,
      tone: 'sky' as const,
      alert: failed > 0,
      angle: Math.PI * 0.52,
      radius: 6.4,
      y: -0.25,
      color: 0x22d3ee,
    },
    {
      key: 'cost' as CommandNodeKey,
      title: '算力消费与监控',
      value: `今日 ${moneyText(props.cost?.today)}`,
      sub: alertCount.value ? `${alertCount.value} 条告警待处理` : `累计 ${moneyText(props.cost?.total)}`,
      tone: 'amber' as const,
      alert: alertCount.value > 0,
      angle: Math.PI * 0.86,
      radius: 6.7,
      y: 1.4,
      color: 0xfbbf24,
    },
  ]
})

let renderer: THREE.WebGLRenderer | null = null
let composer: EffectComposer | null = null
let bloomPass: UnrealBloomPass | null = null
let scene: THREE.Scene | null = null
let camera: THREE.PerspectiveCamera | null = null
let controls: OrbitControls | null = null
let resizeObserver: ResizeObserver | null = null
let rafId = 0

let coreGroup: THREE.Group | null = null
let innerCore: THREE.Mesh | null = null
let outerCage: THREE.Mesh | null = null
let gyroRing1: THREE.Mesh | null = null
let gyroRing2: THREE.Mesh | null = null
let radarGroup: THREE.Group | null = null
let starField: THREE.Points | null = null

interface SatRuntime {
  key: CommandNodeKey
  group: THREE.Group
  ring: THREE.Mesh
  core: THREE.Mesh
  arcMat: THREE.LineBasicMaterial
  anchorWorld: THREE.Vector3
  baseY: number
  phase: number
  curve: THREE.QuadraticBezierCurve3
  pulses: Array<{ mesh: THREE.Mesh; offset: number }>
}

const sats: SatRuntime[] = []
const disposables: Array<{ dispose: () => void }> = []

function track<T extends { dispose: () => void }>(item: T): T {
  disposables.push(item)
  return item
}

function resetCamera() {
  if (!camera || !controls) return
  camera.position.set(0, 5.6, 15.2)
  controls.target.set(0, -0.35, 0)
  controls.update()
}

defineExpose({ resetCamera })

watch(() => props.autoRotate, (val) => {
  if (controls) controls.autoRotate = val
})

function syncNodeVisuals() {
  const isBusy = busy.value
  if (innerCore) {
    (innerCore.material as THREE.MeshBasicMaterial).color.setHex(isBusy ? 0x00f5d4 : 0x38bdf8)
  }
  if (outerCage) {
    (outerCage.material as THREE.MeshBasicMaterial).color.setHex(isBusy ? 0xa855f7 : 0x818cf8)
  }
  if (bloomPass) {
    bloomPass.strength = isBusy ? 1.15 : 0.85
  }
  for (const s of sats) {
    const cfg = nodeConfigs.value.find(c => c.key === s.key)
    if (!cfg) continue
    const isActive = props.activeNode === s.key
    const color = cfg.alert ? 0xf87171 : cfg.color
    ;(s.core.material as THREE.MeshBasicMaterial).color.setHex(color)
    ;(s.ring.material as THREE.MeshBasicMaterial).color.setHex(color)
    ;(s.ring.material as THREE.MeshBasicMaterial).opacity = isActive ? 0.95 : 0.62
    s.arcMat.color.setHex(color)
    s.arcMat.opacity = isActive ? 0.92 : 0.36
    for (const p of s.pulses) {
      ;(p.mesh.material as THREE.MeshBasicMaterial).color.setHex(cfg.alert ? 0xfca5a5 : color)
      p.mesh.scale.setScalar(isActive ? 1.45 : 1)
    }
  }
}

watch([busy, alertCount, () => props.activeNode], syncNodeVisuals)

onMounted(() => {
  const host = containerRef.value
  if (!host || typeof window === 'undefined') return
  const width = Math.max(host.clientWidth, 320)
  const height = Math.max(host.clientHeight, 320)
  const reducedMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)')?.matches ?? false

  try {
    renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'high-performance' })
  } catch {
    return
  }

  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2))
  renderer.setSize(width, height)
  renderer.toneMapping = THREE.ACESFilmicToneMapping
  renderer.toneMappingExposure = 1.12
  host.appendChild(renderer.domElement)

  scene = new THREE.Scene()
  scene.fog = new THREE.FogExp2(0x040814, 0.025)

  camera = new THREE.PerspectiveCamera(48, width / height, 0.1, 160)
  camera.position.set(0, 5.6, 15.2)

  controls = new OrbitControls(camera, renderer.domElement)
  controls.enableDamping = true
  controls.dampingFactor = 0.06
  controls.enablePan = false
  controls.minDistance = 9.0
  controls.maxDistance = 26
  controls.maxPolarAngle = Math.PI * 0.48
  controls.minPolarAngle = Math.PI * 0.14
  controls.autoRotate = props.autoRotate && !reducedMotion
  controls.autoRotateSpeed = 0.42
  controls.target.set(0, -0.35, 0)
  controls.update()

  composer = new EffectComposer(renderer)
  composer.addPass(new RenderPass(scene, camera))
  bloomPass = new UnrealBloomPass(new THREE.Vector2(width, height), 0.85, 0.48, 0.2)
  composer.addPass(bloomPass)
  composer.addPass(new OutputPass())

  // 1. 中央 AI 神经反应堆
  coreGroup = new THREE.Group()
  coreGroup.position.set(0, 1.0, 0)
  scene.add(coreGroup)

  innerCore = new THREE.Mesh(
    track(new THREE.IcosahedronGeometry(1.12, 1)),
    track(new THREE.MeshBasicMaterial({ color: 0x38bdf8, wireframe: true, transparent: true, opacity: 0.9 })),
  )
  coreGroup.add(innerCore)

  const glowSphere = new THREE.Mesh(
    track(new THREE.SphereGeometry(0.68, 24, 24)),
    track(new THREE.MeshBasicMaterial({ color: 0x0ea5e9, transparent: true, opacity: 0.35 })),
  )
  coreGroup.add(glowSphere)

  outerCage = new THREE.Mesh(
    track(new THREE.IcosahedronGeometry(1.62, 0)),
    track(new THREE.MeshBasicMaterial({ color: 0x818cf8, wireframe: true, transparent: true, opacity: 0.38 })),
  )
  coreGroup.add(outerCage)

  gyroRing1 = new THREE.Mesh(
    track(new THREE.TorusGeometry(2.15, 0.025, 12, 96)),
    track(new THREE.MeshBasicMaterial({ color: 0x38bdf8, transparent: true, opacity: 0.55 })),
  )
  gyroRing1.rotation.x = Math.PI * 0.34
  coreGroup.add(gyroRing1)

  gyroRing2 = new THREE.Mesh(
    track(new THREE.TorusGeometry(2.55, 0.02, 12, 96)),
    track(new THREE.MeshBasicMaterial({ color: 0xa78bfa, transparent: true, opacity: 0.4 })),
  )
  gyroRing2.rotation.y = Math.PI * 0.28
  gyroRing2.rotation.x = -Math.PI * 0.25
  coreGroup.add(gyroRing2)

  // 2. 底部极坐标全息雷达底盘
  radarGroup = new THREE.Group()
  radarGroup.position.set(0, -1.65, 0)
  scene.add(radarGroup)

  for (const [idx, r] of [3.2, 5.4, 7.6, 10.2].entries()) {
    const ringGeo = track(new THREE.RingGeometry(r - 0.025, r, 96))
    ringGeo.rotateX(-Math.PI / 2)
    const ringMat = track(new THREE.MeshBasicMaterial({
      color: idx % 2 === 0 ? 0x38bdf8 : 0x6366f1,
      transparent: true,
      opacity: 0.18 - idx * 0.03,
      side: THREE.DoubleSide,
    }))
    radarGroup.add(new THREE.Mesh(ringGeo, ringMat))
  }
  const gridHelper = new THREE.PolarGridHelper(10.5, 12, 4, 64, 0x1e3a5f, 0x0f2544)
  if (Array.isArray(gridHelper.material)) {
    gridHelper.material.forEach(m => { m.transparent = true; m.opacity = 0.25; track(m) })
  } else {
    gridHelper.material.transparent = true
    gridHelper.material.opacity = 0.25
    track(gridHelper.material)
  }
  track(gridHelper.geometry)
  radarGroup.add(gridHelper)

  // 3. 深空漂浮微粒星海
  const starCount = 900
  const starPos = new Float32Array(starCount * 3)
  for (let i = 0; i < starCount; i++) {
    const rad = 12 + Math.random() * 28
    const theta = Math.random() * Math.PI * 2
    const phi = (Math.random() - 0.5) * Math.PI * 0.8
    starPos[i * 3] = Math.cos(theta) * Math.cos(phi) * rad
    starPos[i * 3 + 1] = Math.sin(phi) * rad * 0.75 + 1.0
    starPos[i * 3 + 2] = Math.sin(theta) * Math.cos(phi) * rad
  }
  const starGeo = track(new THREE.BufferGeometry())
  starGeo.setAttribute('position', new THREE.BufferAttribute(starPos, 3))
  starField = new THREE.Points(
    starGeo,
    track(new THREE.PointsMaterial({ color: 0x7dd3fc, size: 0.11, transparent: true, opacity: 0.65, sizeAttenuation: true })),
  )
  scene.add(starField)

  // 4. 构建 6 大业务卫星站 + 弧形光纤 + 高速穿梭光粒
  const pulseGeo = track(new THREE.SphereGeometry(0.095, 10, 10))
  const satCoreGeo = track(new THREE.OctahedronGeometry(0.42, 1))
  const satRingGeo = track(new THREE.TorusGeometry(0.74, 0.025, 10, 64))

  const centerVec = new THREE.Vector3(0, 1.0, 0)
  for (const [idx, cfg] of nodeConfigs.value.entries()) {
    const pos = new THREE.Vector3(Math.cos(cfg.angle) * cfg.radius, cfg.y, Math.sin(cfg.angle) * cfg.radius)
    const group = new THREE.Group()
    group.position.copy(pos)
    scene.add(group)

    const satCore = new THREE.Mesh(
      satCoreGeo,
      track(new THREE.MeshBasicMaterial({ color: cfg.color, wireframe: true })),
    )
    const satInner = new THREE.Mesh(
      track(new THREE.SphereGeometry(0.24, 16, 16)),
      track(new THREE.MeshBasicMaterial({ color: cfg.color, transparent: true, opacity: 0.75 })),
    )
    const satRing = new THREE.Mesh(
      satRingGeo,
      track(new THREE.MeshBasicMaterial({ color: cfg.color, transparent: true, opacity: 0.65 })),
    )
    satRing.rotation.x = Math.PI * 0.42
    group.add(satCore, satInner, satRing)

    // 垂直能量柱落到雷达底盘上
    const dropGeo = track(new THREE.BufferGeometry().setFromPoints([
      new THREE.Vector3(pos.x, pos.y - 0.5, pos.z),
      new THREE.Vector3(pos.x, -1.65, pos.z),
    ]))
    scene.add(new THREE.Line(dropGeo, track(new THREE.LineBasicMaterial({ color: cfg.color, transparent: true, opacity: 0.24 }))))

    // 弧形光纤连接中央核与卫星节点
    const mid = centerVec.clone().lerp(pos, 0.5)
    mid.y += 1.45
    const curve = new THREE.QuadraticBezierCurve3(centerVec.clone(), mid, pos.clone())
    const curvePts = curve.getPoints(44)
    const arcGeo = track(new THREE.BufferGeometry().setFromPoints(curvePts))
    const arcMat = track(new THREE.LineBasicMaterial({ color: cfg.color, transparent: true, opacity: 0.4 }))
    scene.add(new THREE.Line(arcGeo, arcMat))

    // 4 颗穿梭发光粒子
    const pulses: Array<{ mesh: THREE.Mesh; offset: number }> = []
    for (let k = 0; k < 4; k++) {
      const pMesh = new THREE.Mesh(
        pulseGeo,
        track(new THREE.MeshBasicMaterial({ color: cfg.color, transparent: true, opacity: 0.92 })),
      )
      scene.add(pMesh)
      pulses.push({ mesh: pMesh, offset: k / 4 })
    }

    sats.push({
      key: cfg.key,
      group,
      ring: satRing,
      core: satCore,
      arcMat,
      anchorWorld: pos.clone().add(new THREE.Vector3(0, 0.85, 0)),
      baseY: cfg.y,
      phase: idx * 1.05,
      curve,
      pulses,
    })
  }

  syncNodeVisuals()

  resizeObserver = new ResizeObserver((entries) => {
    const entry = entries[0]
    if (!entry || !renderer || !composer || !camera) return
    const w = Math.max(entry.contentRect.width, 200)
    const h = Math.max(entry.contentRect.height, 200)
    camera.aspect = w / h
    camera.updateProjectionMatrix()
    renderer.setSize(w, h)
    composer.setSize(w, h)
  })
  resizeObserver.observe(host)

  const clock = new THREE.Clock()
  const tmpVec = new THREE.Vector3()

  const tick = () => {
    rafId = requestAnimationFrame(tick)
    const t = clock.getElapsedTime()
    const speedMul = reducedMotion ? 0 : busy.value ? 1.85 : 1.0

    if (coreGroup && innerCore && outerCage && gyroRing1 && gyroRing2) {
      innerCore.rotation.y = t * 0.55 * speedMul
      innerCore.rotation.x = t * 0.28 * speedMul
      outerCage.rotation.y = -t * 0.32 * speedMul
      gyroRing1.rotation.z = t * 0.65 * speedMul
      gyroRing2.rotation.z = -t * 0.48 * speedMul
      const pulseScale = 1 + Math.sin(t * (busy.value ? 4.2 : 2.1)) * (busy.value ? 0.065 : 0.03)
      coreGroup.scale.setScalar(reducedMotion ? 1 : pulseScale)
    }
    if (radarGroup && !reducedMotion) {
      radarGroup.rotation.y = -t * 0.08
    }
    if (starField && !reducedMotion) {
      starField.rotation.y = t * 0.025
    }

    const baseFlowSpeed = busy.value ? 0.46 : 0.22
    const rectW = host.clientWidth || width
    const rectH = host.clientHeight || height
    const cfgs = nodeConfigs.value
    const nextTags: ProjectedTag[] = []

    for (const s of sats) {
      const isActive = props.activeNode === s.key
      const floatY = reducedMotion ? 0 : Math.sin(t * 1.4 + s.phase) * 0.16
      s.group.position.y = s.baseY + floatY
      const activeMul = isActive && !reducedMotion ? 2.1 : 1
      s.core.rotation.y = t * 0.8 * speedMul * activeMul
      s.ring.rotation.z = t * 0.9 * speedMul * activeMul
      if (isActive && !reducedMotion) {
        s.group.scale.setScalar(1 + Math.sin(t * 6.0) * 0.12)
      } else {
        s.group.scale.setScalar(1)
      }

      const satFlow = isActive ? baseFlowSpeed * 1.85 : baseFlowSpeed
      for (const p of s.pulses) {
        const u = reducedMotion ? p.offset : (t * satFlow + p.offset + s.phase * 0.13) % 1
        s.curve.getPoint(u, tmpVec)
        p.mesh.position.copy(tmpVec)
      }

      if (camera) {
        tmpVec.set(s.group.position.x, s.group.position.y + 0.92, s.group.position.z)
        tmpVec.project(camera)
        if (tmpVec.z <= 1) {
          const sx = (tmpVec.x * 0.5 + 0.5) * rectW
          const sy = (-tmpVec.y * 0.5 + 0.5) * rectH
          const cfg = cfgs.find(c => c.key === s.key)
          if (cfg) {
            nextTags.push({
              key: cfg.key,
              title: cfg.title,
              value: cfg.value,
              sub: cfg.sub,
              tone: cfg.tone,
              alert: cfg.alert,
              active: isActive,
              x: Math.max(96, Math.min(rectW - 96, sx)),
              y: Math.max(84, Math.min(rectH - 220, sy)),
              opacity: tmpVec.z < 0.98 ? 1 : 0.35,
            })
          }
        }
      }
    }

    nodeTags.value = nextTags
    controls?.update()
    composer?.render()
  }

  tick()
})

onBeforeUnmount(() => {
  cancelAnimationFrame(rafId)
  resizeObserver?.disconnect()
  controls?.dispose()
  for (const d of disposables) d.dispose()
  disposables.length = 0
  sats.length = 0
  composer?.dispose()
  renderer?.dispose()
  if (renderer?.domElement?.parentNode) {
    renderer.domElement.parentNode.removeChild(renderer.domElement)
  }
  renderer = null
  composer = null
  scene = null
  camera = null
  controls = null
})
</script>

<style scoped>
.cc-canvas-wrap {
  position: absolute;
  inset: 0;
  overflow: hidden;
  background:
    radial-gradient(circle at 50% 40%, rgba(14, 165, 233, 0.14) 0%, rgba(9, 17, 36, 0.72) 48%, #040814 100%);
}
.cc-canvas-wrap :deep(canvas) {
  display: block;
  width: 100%;
  height: 100%;
}

.cc-tags-layer {
  position: absolute;
  inset: 0;
  pointer-events: none;
  z-index: 6;
}

.cc-node-tag {
  position: absolute;
  left: 0;
  top: 0;
  pointer-events: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 138px;
  max-width: 196px;
  padding: 7px 11px;
  border: 1px solid rgba(56, 189, 248, 0.36);
  border-radius: 11px;
  background: rgba(7, 13, 28, 0.84);
  box-shadow: 0 10px 26px rgba(0, 0, 0, 0.55), inset 0 1px 0 rgba(255, 255, 255, 0.08);
  backdrop-filter: blur(12px);
  text-align: left;
  cursor: pointer;
  transition: border-color 0.16s ease, box-shadow 0.16s ease, background 0.16s ease;
}
.cc-node-tag:hover {
  background: rgba(12, 24, 48, 0.96);
  border-color: #7dd3fc;
  box-shadow: 0 0 22px rgba(56, 189, 248, 0.35);
  z-index: 10;
}
.cc-tag-head { display: flex; align-items: center; gap: 6px; }
.cc-dot { width: 7px; height: 7px; border-radius: 50%; background: #38bdf8; box-shadow: 0 0 8px #38bdf8; flex: none; }
.cc-tag-title { font-size: 11px; color: #94a3b8; white-space: nowrap; }
.cc-tag-live {
  margin-left: auto;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(56, 189, 248, 0.24);
  color: #7dd3fc;
  font-size: 9px;
  font-style: normal;
  font-weight: 700;
  letter-spacing: 0.05em;
}
.cc-tag-value { font-size: 13.5px; font-weight: 700; color: #f8fafc; font-variant-numeric: tabular-nums; white-space: nowrap; }
.cc-tag-sub { font-size: 10.5px; color: #7dd3fc; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

.cc-node-tag.tone-violet { border-color: rgba(192, 132, 252, 0.45); }
.cc-node-tag.tone-violet .cc-dot { background: #c084fc; box-shadow: 0 0 8px #c084fc; }
.cc-node-tag.tone-violet .cc-tag-sub { color: #e9d5ff; }

.cc-node-tag.tone-purple { border-color: rgba(129, 140, 248, 0.42); }
.cc-node-tag.tone-purple .cc-dot { background: #818cf8; box-shadow: 0 0 8px #818cf8; }
.cc-node-tag.tone-purple .cc-tag-sub { color: #c7d2fe; }

.cc-node-tag.tone-green { border-color: rgba(52, 211, 153, 0.42); }
.cc-node-tag.tone-green .cc-dot { background: #34d399; box-shadow: 0 0 8px #34d399; }
.cc-node-tag.tone-green .cc-tag-sub { color: #a7f3d0; }

.cc-node-tag.tone-amber { border-color: rgba(251, 191, 36, 0.42); }
.cc-node-tag.tone-amber .cc-dot { background: #fbbf24; box-shadow: 0 0 8px #fbbf24; }
.cc-node-tag.tone-amber .cc-tag-sub { color: #fde68a; }

.cc-node-tag.is-active {
  border-color: rgba(56, 189, 248, 0.9);
  box-shadow: 0 0 26px rgba(56, 189, 248, 0.45), inset 0 1px 0 rgba(255, 255, 255, 0.16);
  z-index: 9;
}

.cc-node-tag.is-alert { border-color: rgba(248, 113, 113, 0.68); box-shadow: 0 0 18px rgba(248, 113, 113, 0.28); }
.cc-node-tag.is-alert .cc-dot { background: #f87171; box-shadow: 0 0 10px #f87171; }
.cc-node-tag.is-alert .cc-tag-sub { color: #fca5a5; }
</style>
