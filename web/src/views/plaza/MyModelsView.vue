<script setup lang="ts">
import { computed } from 'vue'
import { Plus, RefreshCw, UsersRound } from '@lucide/vue'
import PageHeader from '@/components/PageHeader.vue'
import PlazaCatalog from '@/components/plaza/PlazaCatalog.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { usePlazaData } from '@/composables/usePlazaData'
import { plazaApi } from '@/lib/endpoints'
import { isNonUnitMultiplier, multiplierLabel, MULTIPLIER_TONE_CLASSES, multiplierTone } from '@/lib/groups'
import { consolePath } from '@/lib/paths'
import { useAuthStore } from '@/stores/auth'

// "我的模型": every model the user can call (own + shared + platform channels).
const auth = useAuthStore()
const { items, loading, error, currency, load } = usePlazaData(signal => plazaApi.mine(signal))
const canAddChannel = computed(() => auth.can('channels.write'))
const newChannel = { path: consolePath('channels'), query: { new: '1' } }

/** phase8 §1.1: the group multiplier (from /api/me, else from the items). */
const groupMultiplier = computed(() => {
  const own = auth.group?.priceMultiplier
  if (own)
    return isNonUnitMultiplier(own) ? own : null
  return items.value.find(m => isNonUnitMultiplier(m.priceMultiplier))?.priceMultiplier ?? null
})

</script>

<template>
  <div class="space-y-6">
    <PageHeader title="我的模型" description="先用自有渠道，再用共享渠道，这两者都不计费；都不可用时才用平台渠道，按价格或套餐额度计费。">
      <template #actions>
        <Button variant="outline" size="sm" :disabled="loading" @click="load">
          <RefreshCw :class="loading ? 'animate-spin' : ''" />
          刷新
        </Button>
        <Button v-if="canAddChannel" size="sm" as-child data-testid="add-channel">
          <RouterLink :to="newChannel">
            <Plus />
            添加我的渠道
          </RouterLink>
        </Button>
      </template>
    </PageHeader>

    <p v-if="groupMultiplier" class="bg-muted/40 flex flex-wrap items-center gap-x-2 gap-y-1 rounded-lg border px-3 py-2 text-sm" data-testid="my-group">
      <UsersRound class="text-muted-foreground size-4" aria-hidden="true" />
      <span>你的分组：<strong class="font-medium">{{ auth.group?.name || '—' }}</strong></span>
      <Badge variant="outline" class="font-normal tabular-nums" :class="MULTIPLIER_TONE_CLASSES[multiplierTone(groupMultiplier)]">
        {{ multiplierLabel(groupMultiplier) }}
      </Badge>
      <span class="text-muted-foreground text-xs">下方平台渠道价格已按分组倍率计算，划线价为原价。</span>
    </p>

    <PlazaCatalog
      mode="mine"
      :items="items"
      :loading="loading"
      :error="error"
      :currency="currency"
      empty-title="暂无可用模型"
      empty-description="平台还没有对你开放的模型，你也可以添加自己的渠道。"
      @retry="load"
    >
      <template #empty>
        <Button v-if="canAddChannel" size="sm" as-child>
          <RouterLink :to="newChannel">
            <Plus />
            添加我的渠道
          </RouterLink>
        </Button>
      </template>
    </PlazaCatalog>
  </div>
</template>
