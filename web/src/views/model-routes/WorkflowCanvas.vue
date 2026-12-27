<script setup lang="ts">
import type { Port, Workflow, WorkflowNode } from '@/lib/modelWorkflow'
import { Bot, Circle, CircleDot, GitBranch, Maximize2, Minus, Plus, Sparkles, X } from '@lucide/vue'
import { useElementSize } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { branchTitle, destinations, nodeNames } from '@/lib/modelWorkflow'
import { headerHeight, nodeWidth, portHeight, workflowLayout } from './workflowLayout'

const props = defineProps<{ graph: Workflow, selected: string, trial?: { node: WorkflowNode, port: number }[] }>()
const emit = defineEmits<{ select: [id: string], connect: [from: string, port: number, to: string] }>()
const icons = { condition: GitBranch, classifier: Sparkles, model: Bot }
const colors = {
  classifier: 'bg-violet-500/10 text-violet-600 dark:text-violet-400',
  condition: 'bg-sky-500/10 text-sky-700 dark:text-sky-400',
  model: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
}
const layout = computed(() => workflowLayout(props.graph))
const viewport = ref<HTMLElement>()
const { width, height } = useElementSize(viewport)
const zoom = ref<number>()
const scale = computed(() => zoom.value ?? Math.max(0.65, Math.min(1, width.value / layout.value.width, height.value / layout.value.height)))
const link = defineModel<Port | undefined>('link')
const allowed = computed(() => link.value ? destinations(props.graph, link.value.from).map(n => n.id) : [])
const isSelected = (id: string) => props.trial ? props.trial.some(step => step.node.id === id) : props.selected === id
const active = (from: string, port: number) => props.trial?.some(step => step.node.id === from && step.port === port)
function select(id: string) {
  if (props.trial) return
  if (link.value) {
    if (!allowed.value.includes(id)) return
    emit('connect', link.value.from, link.value.port, id)
    link.value = undefined
  }
  else emit('select', id)
}
function startLink(from: string, port: number) {
  if (props.trial) return
  if (link.value?.from === from && link.value.port === port) link.value = undefined
  else {
    emit('select', from)
    link.value = { from, port }
  }
}
watch(() => [props.graph.nodes.length, !!props.trial, props.graph.entry], () => { link.value = undefined })
watch(() => props.selected, id => {
  if (link.value && id !== link.value.from) link.value = undefined
  const el = viewport.value
  const item = layout.value.items.find(i => i.n.id === id)
  if (el && item && !link.value) {
    el.scrollTo({ left: (item.x + nodeWidth / 2) * scale.value - el.clientWidth / 2, top: (item.y + item.h / 2) * scale.value - el.clientHeight / 2 })
  }
}, { flush: 'post' })
</script>

<template>
  <div class="relative min-w-0" @keydown.esc="link = undefined">
    <div ref="viewport" class="workflow-grid h-[340px] overflow-auto overscroll-contain lg:h-[clamp(380px,48vh,640px)]">
      <div class="grid min-h-full min-w-full place-items-center" :style="{ width: layout.width * scale + 'px', height: layout.height * scale + 'px' }">
        <div class="relative" :style="{ width: layout.width * scale + 'px', height: layout.height * scale + 'px' }">
          <div class="absolute top-0 left-0 origin-top-left" :style="{ transform: `scale(${scale})`, width: layout.width + 'px', height: layout.height + 'px' }">
            <svg aria-hidden="true" class="pointer-events-none absolute inset-0 size-full" fill="none">
              <path
                v-for="line in layout.lines" :key="line.from + ':' + line.index" :d="line.d"
                :class="active(line.from, line.index) ? 'stroke-emerald-600' : !trial && (line.from === selected || line.to === selected) ? 'stroke-foreground/65' : 'stroke-muted-foreground/40'"
                :stroke-width="active(line.from, line.index) ? 2.5 : 1.5" vector-effect="non-scaling-stroke" :stroke-dasharray="line.fallback ? '4 4' : undefined"
              />
            </svg>
            <Card
              v-for="{ n, x, y, h, ports, detached } in layout.items" :key="n.id"
              :style="{ top: y + 'px', left: x + 'px', height: h + 'px', width: nodeWidth + 'px' }"
              class="absolute gap-0 overflow-visible rounded-xl py-0 shadow-sm transition-colors"
              :class="[detached && 'border-dashed', isSelected(n.id) && (trial ? 'border-emerald-600 ring-2 ring-emerald-500/20' : 'border-foreground/70 ring-2 ring-foreground/10'), link && allowed.includes(n.id) && 'border-sky-500 ring-2 ring-sky-500/15']"
            >
              <Button
                variant="ghost" :aria-label="(link ? '连接到' : '编辑') + n.name" :aria-pressed="isSelected(n.id)" :disabled="!!link && !allowed.includes(n.id)"
                class="relative w-full justify-start gap-2 rounded-xl px-3 text-left disabled:opacity-75" :class="trial && 'pointer-events-none'" :tabindex="trial ? -1 : 0"
                :style="{ height: headerHeight - 2 + 'px' }" @click="select(n.id)"
              >
                <span v-if="graph.entry !== n.id" class="bg-card border-muted-foreground/70 absolute -left-1.5 size-2.5 rounded-full border-2" />
                <span class="grid size-8 shrink-0 place-items-center rounded-lg" :class="colors[n.kind]">
                  <component :is="icons[n.kind]" class="size-4" />
                </span>
                <span class="grid min-w-0 flex-1 gap-1">
                  <span class="flex min-w-0 items-center gap-1">
                    <span class="truncate text-[13px] font-semibold">{{ n.name || nodeNames[n.kind] }}</span>
                    <Badge v-if="graph.entry === n.id" variant="secondary" class="shrink-0 px-1 text-[10px]">入口</Badge>
                  </span>
                  <span class="text-muted-foreground truncate text-[11px]" :class="n.kind !== 'condition' && 'font-mono'" :title="n.model">
                    {{ n.kind === 'condition' ? '本地判断 · 按顺序匹配' : n.model || '待选模型' }}
                  </span>
                </span>
              </Button>
              <div v-if="ports.length" class="border-t pt-px">
                <Button
                  v-for="(b, i) in ports" :key="i" variant="ghost" :tabindex="trial ? -1 : 0"
                  :style="{ height: portHeight + 'px' }" :title="branchTitle(b)" :aria-label="`连接 ${n.name} 的${branchTitle(b)}`"
                  class="relative w-full justify-start gap-2 rounded-none px-3 text-xs font-normal"
                  :class="[active(n.id, i) && 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300', trial && 'pointer-events-none', link?.from === n.id && link.port === i && 'bg-sky-500/10']"
                  @click="startLink(n.id, i)"
                >
                  <span class="text-muted-foreground w-3 text-[10px] tabular-nums">{{ i === ports.length - 1 ? '↳' : i + 1 }}</span>
                  <span class="truncate" :class="i === ports.length - 1 && 'text-muted-foreground'">{{ branchTitle(b) }}</span>
                  <component :is="b.to ? CircleDot : Circle" class="bg-card absolute -right-[7px] size-3 rounded-full" :class="b.to ? 'text-muted-foreground' : 'text-amber-600'" />
                </Button>
              </div>
            </Card>
          </div>
        </div>
      </div>
    </div>
    <div class="bg-card flex flex-wrap items-center gap-1 border-t px-2 py-1.5">
      <Button variant="ghost" size="icon-xs" aria-label="缩小" @click="zoom = Math.max(0.35, scale - 0.1)">
        <Minus />
      </Button>
      <span class="w-11 text-center text-xs tabular-nums">{{ Math.round(scale * 100) }}%</span>
      <Button variant="ghost" size="icon-xs" aria-label="放大" @click="zoom = Math.min(1.5, scale + 0.1)">
        <Plus />
      </Button>
      <Button variant="ghost" size="icon-xs" aria-label="适应画布" @click="zoom = Math.min(1, width / layout.width, height / layout.height)">
        <Maximize2 />
      </Button>
      <span class="text-muted-foreground ml-auto text-xs" role="status">
        {{ trial ? '绿色为模拟路径' : link ? '选蓝框节点，或在上方添加下一级' : '点节点编辑，点分支连线' }}
      </span>
      <Button v-if="link" variant="ghost" size="icon-xs" aria-label="取消连线" @click="link = undefined">
        <X />
      </Button>
    </div>
  </div>
</template>

<style scoped>
.workflow-grid {
  background-color: color-mix(in srgb, var(--muted) 28%, var(--background));
  background-image: radial-gradient(color-mix(in srgb, var(--muted-foreground) 24%, transparent) 0.9px, transparent 1px);
  background-size: 16px 16px;
}
</style>
