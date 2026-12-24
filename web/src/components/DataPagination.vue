<script setup lang="ts">
import { computed } from 'vue'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { Pagination, PaginationContent, PaginationEllipsis, PaginationItem, PaginationNext, PaginationPrevious } from '@/components/ui/pagination'

const props = defineProps<{ page: number, pageSize: number, total: number, disabled?: boolean }>()
const emit = defineEmits<{ 'update:page': [page: number] }>()

const pageCount = computed(() => Math.max(1, Math.ceil(props.total / props.pageSize)))
const from = computed(() => (props.total === 0 ? 0 : (props.page - 1) * props.pageSize + 1))
const to = computed(() => Math.min(props.total, props.page * props.pageSize))

function go(p: number) {
  const next = Math.min(Math.max(1, p), pageCount.value)
  if (next !== props.page)
    emit('update:page', next)
}
</script>

<template>
  <div class="flex flex-col items-center justify-between gap-3 text-sm sm:flex-row">
    <p class="text-muted-foreground tabular-nums">
      共 {{ total }} 条<span v-if="total > 0">，第 {{ from }}–{{ to }} 条</span>
    </p>
    <Pagination
      v-if="pageCount > 1"
      class="mx-0 w-auto"
      :page="page"
      :total="total"
      :items-per-page="pageSize"
      :sibling-count="1"
      :disabled="disabled"
      show-edges
      @update:page="go"
    >
      <PaginationContent v-slot="{ items }">
        <PaginationPrevious size="icon-sm" class="px-0!" aria-label="上一页">
          <ChevronLeft />
        </PaginationPrevious>
        <template v-for="(item, i) in items" :key="i">
          <PaginationItem v-if="item.type === 'page'" :value="item.value" size="icon-sm" class="w-auto min-w-8 px-2 tabular-nums" :is-active="item.value === page" :aria-label="`第 ${item.value} 页`">
            {{ item.value }}
          </PaginationItem>
          <PaginationEllipsis v-else :index="i" class="size-8" />
        </template>
        <PaginationNext size="icon-sm" class="px-0!" aria-label="下一页">
          <ChevronRight />
        </PaginationNext>
      </PaginationContent>
    </Pagination>
  </div>
</template>
