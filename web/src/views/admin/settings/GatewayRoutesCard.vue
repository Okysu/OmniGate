<script setup lang="ts">
// Data-plane routes of this instance (docs/contracts/plugin-routes.md §9).
import type { GatewayRouteProvider, GatewayRoutesResponse } from '@/lib/types'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { errorMessage } from '@/lib/api'
import { settingsApi } from '@/lib/endpoints'
import { isAbortError } from '@/lib/query'
import RouteDryRunDialog from './RouteDryRunDialog.vue'

/** The saved switch: the list is reloaded when it changes. */
const props = defineProps<{ enabled?: boolean }>()

const REASONS: Record<string, string> = {
  disabled: '插件路由已关闭',
  not_platform: '不是平台渠道',
  conflict: '与其他插件的声明冲突',
}

const data = ref<GatewayRoutesResponse | null>(null)
const error = ref('')
const showCore = ref(false)
const dryRunOpen = ref(false)
let controller: AbortController | null = null

async function load() {
  controller?.abort()
  const ctrl = controller = new AbortController()
  error.value = ''
  try {
    data.value = await settingsApi.gatewayRoutes(ctrl.signal)
  }
  catch (err) {
    if (!isAbortError(err))
      error.value = errorMessage(err)
  }
}
watch(() => props.enabled, load, { immediate: true })
onBeforeUnmount(() => controller?.abort())

const plugin = computed(() => data.value?.items.filter(r => r.source === 'plugin') ?? [])
const core = computed(() => data.value?.items.filter(r => r.source === 'core') ?? [])

function state(p: GatewayRouteProvider) {
  return p.active ? '生效' : REASONS[p.reason ?? ''] ?? '未生效'
}
</script>

<template>
  <SettingGroup title="网关地址" description="插件注册的地址由哪些渠道提供，以及没有生效的原因。">
    <template #action>
      <Button v-if="core.length" type="button" variant="ghost" size="sm" @click="showCore = !showCore">
        {{ showCore ? '隐藏内置地址' : `显示内置地址（${core.length}）` }}
      </Button>
      <Button v-if="plugin.length" type="button" variant="outline" size="sm" @click="dryRunOpen = true">
        试运行
      </Button>
    </template>
    <div v-if="error" class="flex items-center gap-3 px-6 py-5 text-sm">
      <span class="text-destructive">{{ error }}</span>
      <Button type="button" variant="outline" size="sm" @click="load">
        重试
      </Button>
    </div>
    <div v-else-if="!data" class="px-6 py-5">
      <Skeleton class="h-5 w-2/3" />
    </div>
    <template v-else>
      <p v-if="!plugin.length" class="text-muted-foreground px-6 py-5 text-sm">
        启用中的渠道没有使用注册了直通地址的插件。
      </p>
      <div v-for="r in plugin" :key="`${r.method} ${r.path}`" class="space-y-2 px-6 py-4" data-testid="plugin-route">
        <code class="flex items-baseline gap-2 font-mono text-sm break-all">
          <span class="text-muted-foreground w-14 shrink-0 text-xs">{{ r.method }}</span>{{ r.path }}
        </code>
        <ul class="space-y-1.5 pl-16 text-sm">
          <li v-for="p in r.providers" :key="p.channelId">
            <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span>{{ p.channelName }}</span>
              <RouterLink :to="{ name: 'plugin-detail', params: { id: p.pluginId } }" class="text-muted-foreground text-xs hover:underline">
                {{ p.pluginName }} v{{ p.pluginVersion }}
              </RouterLink>
              <Badge :variant="p.active ? 'secondary' : 'outline'" :class="p.reason === 'conflict' && 'border-destructive/40 text-destructive'">
                {{ state(p) }}
              </Badge>
            </div>
            <p v-if="p.unpricedModels?.length" class="mt-0.5 text-xs text-amber-700 dark:text-amber-400">
              按次计费，但以下模型没有设置单次价格，请求不会扣费：{{ p.unpricedModels.join('、') }}
            </p>
          </li>
        </ul>
      </div>
      <ul v-if="showCore" class="grid gap-x-6 gap-y-1 px-6 py-4 @3xl/settings:grid-cols-2">
        <li v-for="r in core" :key="`${r.method} ${r.path}`" class="text-muted-foreground font-mono text-xs break-all">
          <span class="inline-block w-16">{{ r.method }}</span>{{ r.path }}
        </li>
      </ul>
    </template>
  </SettingGroup>
  <RouteDryRunDialog v-model:open="dryRunOpen" :routes="plugin" />
</template>
