<script setup lang="ts">
import type { Component } from 'vue'
import { ref } from 'vue'
import { ArrowDown, Blocks, Bot, Braces, Cpu, MessageSquareText, Pause, Play, Sparkles } from '@lucide/vue'
import AppLogo from '@/components/AppLogo.vue'

interface Node {
  id: string
  title: string
  detail: string
  icon: Component
  tag: string
}

const clients: Node[] = [
  { id: 'openai-chat', title: 'OpenAI Chat Completions', detail: 'POST /v1/chat/completions', icon: MessageSquareText, tag: '直连 / 互转' },
  { id: 'openai-responses', title: 'OpenAI Responses', detail: 'POST /v1/responses', icon: Braces, tag: '直连 / 互转' },
  { id: 'anthropic', title: 'Anthropic Messages', detail: 'POST /v1/messages', icon: Bot, tag: '直连 / 互转' },
]

const upstreams: Node[] = [
  { id: 'openai-up', title: 'OpenAI 系模型', detail: 'GPT、DeepSeek、通义等兼容接口', icon: Sparkles, tag: 'OpenAI' },
  { id: 'claude-up', title: 'Claude 系模型', detail: 'Anthropic Messages 原生协议', icon: Cpu, tag: 'Anthropic' },
  { id: 'plugin-up', title: '更多模型与插件', detail: '通过插件扩展接入的其他服务商', icon: Blocks, tag: 'Plugin' },
]

const steps = [
  { label: '安全鉴权', meta: 'Key / IP / 模型权限' },
  { label: '额度检查', meta: '套餐配额与余额预留' },
  { label: '直连通道优先', meta: '熔断保护 · 自动故障切换' },
  { label: '协议自动转换', meta: '工具调用与思考链无损保留' },
  { label: '实时计费与明细', meta: '逐条写入请求日志' },
]

const activeLane = ref<number | null>(null)
const paused = ref(false)

/** Curves from each of `n` evenly spaced rows to the vertical middle (or back). */
function fan(n: number, reverse = false): string[] {
  return Array.from({ length: n }, (_, i) => {
    const y = ((i + 0.5) / n) * 100
    return reverse ? `M0 50 C52 50, 48 ${y}, 100 ${y}` : `M0 ${y} C52 ${y}, 48 50, 100 50`
  })
}
const inPaths = fan(clients.length)
const outPaths = fan(upstreams.length, true)
</script>

<template>
  <figure
    class="surface-card-highlight bg-background border-border relative rounded-2xl border p-5 sm:p-8"
    :class="{ 'is-paused': paused }"
    aria-labelledby="protocol-diagram-caption"
  >
    <figcaption id="protocol-diagram-caption" class="sr-only">
      你的应用用 OpenAI Chat Completions、OpenAI Responses 或 Anthropic Messages 协议请求平台，平台完成鉴权、额度检查、通道选择与协议转换后，转发到对应的模型服务。
    </figcaption>

    <div class="grid items-stretch gap-4 lg:grid-cols-[minmax(0,1fr)_4.5rem_minmax(0,1.15fr)_4.5rem_minmax(0,1fr)] lg:gap-0 xl:grid-cols-[minmax(0,1fr)_5.5rem_minmax(0,1.12fr)_5.5rem_minmax(0,1fr)]">
      <!-- Clients -->
      <div class="flex min-w-0 flex-col">
        <p class="text-muted-foreground mb-3 text-[13px] font-medium">
          客户端与 SDK
        </p>
        <ul class="grid flex-1 grid-cols-1 gap-2.5 sm:grid-cols-3 lg:flex lg:flex-col lg:justify-between lg:gap-3">
          <li v-for="(n, idx) in clients" :key="n.id" class="flex min-w-0 flex-1">
            <button
              type="button"
              class="m-card-lift bg-card border-border flex w-full min-w-0 items-center gap-3 rounded-xl border px-3.5 py-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
              :class="activeLane === idx ? 'border-action/60 ring-1 ring-action/25' : ''"
              @mouseenter="activeLane = idx"
              @mouseleave="activeLane = null"
              @focus="activeLane = idx"
              @blur="activeLane = null"
            >
              <span
                class="flex size-9 shrink-0 items-center justify-center rounded-lg border transition-colors"
                :class="activeLane === idx ? 'border-action/30 bg-action/10 text-action' : 'border-border bg-muted/60 text-foreground'"
              >
                <component :is="n.icon" class="size-4" aria-hidden="true" />
              </span>
              <span class="min-w-0 flex-1">
                <span class="block truncate text-sm font-medium">{{ n.title }}</span>
                <code class="text-muted-foreground mt-0.5 block truncate font-mono text-[11px]">{{ n.detail }}</code>
              </span>
            </button>
          </li>
        </ul>
      </div>

      <!-- Mobile connector -->
      <div class="flex justify-center lg:hidden" aria-hidden="true">
        <ArrowDown class="text-muted-foreground size-5" />
      </div>

      <!-- Desktop incoming SVG pulse lanes -->
      <div class="hidden flex-col lg:flex" aria-hidden="true">
        <p class="invisible mb-3 text-[13px]">
          &nbsp;
        </p>
        <svg class="w-full flex-1 overflow-visible" viewBox="0 0 100 100" preserveAspectRatio="none">
          <g v-for="(d, i) in inPaths" :key="`in-${i}`">
            <path
              :d="d"
              class="dg-rail"
              :class="activeLane === i ? 'dg-rail--active' : ''"
              vector-effect="non-scaling-stroke"
            />
            <path
              :d="d"
              class="dg-pulse"
              :style="{ animationDelay: `${i * 0.75}s` }"
              vector-effect="non-scaling-stroke"
            />
          </g>
        </svg>
      </div>

      <!-- Gateway Hub -->
      <div class="flex min-w-0 flex-col">
        <p class="text-muted-foreground mb-3 text-[13px] font-medium lg:text-center">
          OmniGate 核心网关
        </p>
        <div class="surface-card-highlight bg-card border-action/35 relative flex flex-1 flex-col justify-center gap-4 rounded-xl border p-4 sm:p-5">
          <div class="flex items-center justify-between gap-2">
            <AppLogo class="shrink-0 text-[15px]" />
            <span class="bg-action/10 text-action inline-flex shrink-0 items-center gap-1.5 rounded-full px-2.5 py-0.5 font-mono text-[11px] font-medium whitespace-nowrap">
              <span class="relative flex size-1.5">
                <span class="m-live-ring bg-action absolute inline-flex h-full w-full rounded-full" />
                <span class="bg-action relative inline-flex size-1.5 rounded-full" />
              </span>
              核心转发
            </span>
          </div>
          <ol class="space-y-2">
            <li v-for="(s, i) in steps" :key="s.label" class="border-border/70 bg-muted/35 flex items-center gap-2.5 rounded-lg border px-3 py-2 text-xs">
              <span class="bg-foreground text-background flex size-5 shrink-0 items-center justify-center rounded font-mono text-[11px] font-semibold">
                {{ i + 1 }}
              </span>
              <span class="min-w-0 flex-1">
                <span class="text-foreground block font-medium">{{ s.label }}</span>
                <span class="text-muted-foreground block truncate text-[11px]">{{ s.meta }}</span>
              </span>
            </li>
          </ol>
        </div>
      </div>

      <!-- Mobile connector -->
      <div class="flex justify-center lg:hidden" aria-hidden="true">
        <ArrowDown class="text-muted-foreground size-5" />
      </div>

      <!-- Desktop outgoing SVG pulse lanes -->
      <div class="hidden flex-col lg:flex" aria-hidden="true">
        <p class="invisible mb-3 text-[13px]">
          &nbsp;
        </p>
        <svg class="w-full flex-1 overflow-visible" viewBox="0 0 100 100" preserveAspectRatio="none">
          <g v-for="(d, i) in outPaths" :key="`out-${i}`">
            <path
              :d="d"
              class="dg-rail"
              :class="activeLane === i ? 'dg-rail--active' : ''"
              vector-effect="non-scaling-stroke"
            />
            <path
              :d="d"
              class="dg-pulse"
              :style="{ animationDelay: `${0.4 + i * 0.75}s` }"
              vector-effect="non-scaling-stroke"
            />
          </g>
        </svg>
      </div>

      <!-- Upstreams -->
      <div class="flex min-w-0 flex-col">
        <p class="text-muted-foreground mb-3 text-[13px] font-medium lg:text-right">
          上游模型服务
        </p>
        <ul class="grid flex-1 grid-cols-1 gap-2.5 sm:grid-cols-3 lg:flex lg:flex-col lg:justify-between lg:gap-3">
          <li v-for="(n, idx) in upstreams" :key="n.id" class="flex min-w-0 flex-1">
            <button
              type="button"
              class="m-card-lift bg-card border-border flex w-full min-w-0 items-center gap-3 rounded-xl border px-3.5 py-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
              :class="activeLane === idx ? 'border-action/60 ring-1 ring-action/25' : ''"
              @mouseenter="activeLane = idx"
              @mouseleave="activeLane = null"
              @focus="activeLane = idx"
              @blur="activeLane = null"
            >
              <span
                class="flex size-9 shrink-0 items-center justify-center rounded-lg border transition-colors"
                :class="activeLane === idx ? 'border-action/30 bg-action/10 text-action' : 'border-border bg-muted/60 text-foreground'"
              >
                <component :is="n.icon" class="size-4" aria-hidden="true" />
              </span>
              <span class="min-w-0 flex-1">
                <span class="block truncate text-sm font-medium">{{ n.title }}</span>
                <span class="text-muted-foreground mt-0.5 block truncate text-[12px]">{{ n.detail }}</span>
              </span>
            </button>
          </li>
        </ul>
      </div>
    </div>

    <!-- Taste-skill motion.md: 32px round pause disc in bottom-right for any continuous animation -->
    <div class="mt-5 flex items-center justify-between gap-3 border-t border-border/60 pt-4">
      <p class="text-muted-foreground text-xs">
        悬停任意客户端或上游节点以高亮路由路径
      </p>
      <button
        type="button"
        class="bg-card border-border text-foreground hover:bg-muted flex size-8 shrink-0 items-center justify-center rounded-full border transition-colors"
        :aria-label="paused ? '恢复脉冲动画' : '暂停脉冲动画'"
        :aria-pressed="paused"
        @click="paused = !paused"
      >
        <Play v-if="paused" class="size-3.5 translate-x-[0.5px]" />
        <Pause v-else class="size-3.5" />
      </button>
    </div>
  </figure>
</template>

<style scoped>
.dg-rail {
  fill: none;
  stroke: var(--border);
  stroke-width: 1.5;
  transition: stroke 150ms var(--m-ease), stroke-width 150ms var(--m-ease);
}

.dg-rail--active {
  stroke: color-mix(in oklch, var(--action) 55%, var(--border));
  stroke-width: 2;
}

.dg-pulse {
  fill: none;
  stroke: var(--action);
  stroke-width: 2;
  stroke-linecap: round;
  stroke-dasharray: 18 140;
  stroke-dashoffset: 158;
  opacity: 0.9;
}

@media (prefers-reduced-motion: no-preference) {
  .dg-pulse {
    animation: dg-travel var(--m-cycle) linear infinite;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dg-pulse {
    display: none;
  }
}

@keyframes dg-travel {
  from {
    stroke-dashoffset: 158;
  }
  to {
    stroke-dashoffset: -18;
  }
}
</style>
