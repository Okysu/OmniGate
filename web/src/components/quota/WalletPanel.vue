<script setup lang="ts">
import type { Wallet } from '@/lib/types'
import { Skeleton } from '@/components/ui/skeleton'
import { useCurrency } from '@/composables/useCurrency'

/** Available balance with a few smaller amounts under it; the slot holds actions. */
defineProps<{
  wallet: Wallet | null
  error?: string | null
  /** Small label / amount pairs under the balance. */
  details: { label: string, value: string }[]
}>()
const { money } = useCurrency()
</script>

<template>
  <div class="flex min-w-0 flex-col justify-center gap-4 p-5">
    <div class="space-y-1.5">
      <p class="text-muted-foreground text-sm">
        可用余额
      </p>
      <Skeleton v-if="!wallet && !error" class="h-8 w-32" />
      <p v-else class="truncate text-3xl leading-tight font-semibold tabular-nums" :title="wallet ? money(wallet.available) : error ?? undefined">
        {{ wallet ? money(wallet.available) : '加载失败' }}
      </p>
    </div>
    <dl v-if="details.length" class="space-y-1.5 text-sm">
      <div v-for="d in details" :key="d.label" class="flex justify-between gap-3">
        <dt class="text-muted-foreground">
          {{ d.label }}
        </dt>
        <dd class="tabular-nums">
          {{ d.value }}
        </dd>
      </div>
    </dl>
    <slot />
  </div>
</template>
