<script setup lang="ts">
import type { FirstByteTiming } from '@/lib/types'
import { formatMs } from '@/lib/format'

defineProps<{ timing: FirstByteTiming }>()
const stages = [
  ['uploadMs', 'Edge 接收正文', '含客户端上传等待和解压'],
  ['parseMs', 'Edge 解析', '请求验证、路由元数据提取和用量预估'],
  ['acquireMs', '连接池取流', '含等待连接、建连和本地准备'],
  ['authMs', '鉴权', 'API Key 校验与请求权限检查'],
  ['routeMs', '路由选择', '候选渠道筛选和排序'],
  ['admissionMs', '额度预留', '套餐与钱包的准入及预留'],
  ['transferMs', '跨境正文回传', '主站按需索取完整请求正文的往返时间'],
  ['dispatchMs', '跨境调度', 'Edge 收到任务前的等待扣除主站处理时间，含传输和排队'],
  ['convertMs', '协议转换', '请求模型映射与协议转换'],
  ['connectMs', '上游连接', '连接池等待或建立连接，含 DNS 和 TLS'],
  ['gatewayMs', '网关及其他', '未单列的网关处理和重试等待'],
  ['jevMs', 'Jev 审查', '同步调用 Jev 分类器的时间'],
  ['pluginMs', '插件 Hook', '首字节之前执行插件的时间，含自定义协议处理'],
  ['headersMs', '等待上游响应头', '请求上传至收到响应头或报错，未单列连接时包含建连耗时'],
  ['streamWaitMs', '等待首个流式事件', '首个可转发事件前等待读取上游流的时间，音频流按首块数据计算'],
] as const
</script>

<template>
  <dl class="grid grid-cols-2 gap-x-4 gap-y-1 text-xs sm:grid-cols-3">
    <div v-for="[key, label, hint] in stages.filter(([k]) => timing[k] != null)" :key="key" :title="hint">
      <dt class="text-muted-foreground">
        {{ label }}
      </dt>
      <dd class="tabular-nums">
        {{ timing[key] == null ? '—' : formatMs(timing[key]) }}
      </dd>
    </div>
  </dl>
</template>
