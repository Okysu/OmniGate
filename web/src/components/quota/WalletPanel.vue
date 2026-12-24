<script setup lang="ts">
import type { Wallet } from '@/lib/types'
import { Skeleton } from '@/components/ui/skeleton'
import { useCurrency } from '@/composables/useCurrency'

/** The solid blue balance panel: available balance and a line of small amounts. */
defineProps<{
  wallet: Wallet | null
  error?: string | null
  /** Small label / amount pairs under the balance. */
  details: { label: string, value: string }[]
}>()
const { money } = useCurrency()
</script>

<template>
  <div class="bg-action text-action-foreground flex min-w-0 flex-col justify-center gap-3 p-5 sm:p-6">
    <p class="text-sm">
      账户可用余额
    </p>
    <Skeleton v-if="!wallet && !error" class="h-10 w-36 bg-current/20" />
    <p v-else class="truncate text-4xl leading-none font-semibold tracking-tight tabular-nums" :title="wallet ? money(wallet.available) : error ?? undefined">
      {{ wallet ? money(wallet.available) : '加载失败' }}
    </p>
    <dl v-if="details.length" class="flex flex-wrap gap-x-5 gap-y-1 text-sm">
      <div v-for="d in details" :key="d.label" class="flex gap-1.5">
        <dt>{{ d.label }}</dt>
        <dd class="font-semibold tabular-nums">
          {{ d.value }}
        </dd>
      </div>
    </dl>
  </div>
</template>
