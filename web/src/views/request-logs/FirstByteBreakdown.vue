<script setup lang="ts">
import type { FirstByteTiming } from '@/lib/types'
import { formatMs } from '@/lib/format'

defineProps<{ timing: FirstByteTiming }>()
const stages = [
  ['gatewayMs', '网关及其他', '其余用时，包括读取请求、鉴权、选路、协议转换和重试退避'],
  ['jevMs', 'Jev 审查', '同步调用 Jev 分类器的时间'],
  ['pluginMs', '插件 Hook', '首字节之前执行插件的时间，含自定义协议处理'],
  ['headersMs', '等待上游响应头', '从发起上游 HTTP 请求到返回响应头或报错，包括连接和上传请求'],
  ['streamWaitMs', '等待首个流式事件', '首个可转发事件前等待读取上游流的时间，音频流按首块数据计算'],
] as const
</script>

<template>
  <dl class="grid grid-cols-2 gap-x-4 gap-y-1 text-xs sm:grid-cols-3">
    <div v-for="[key, label, hint] in stages" :key="key" :title="hint">
      <dt class="text-muted-foreground">
        {{ label }}
      </dt>
      <dd class="tabular-nums">
        {{ timing[key] == null ? '—' : formatMs(timing[key]) }}
      </dd>
    </div>
  </dl>
</template>
