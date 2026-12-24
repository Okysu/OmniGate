<script setup lang="ts">
import type { AppealRecord } from '@/lib/appeal'
import { onMounted, ref } from 'vue'
import { FileSearch, RefreshCw, Scale } from '@lucide/vue'
import { toast } from 'vue-sonner'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import DataPagination from '@/components/DataPagination.vue'
import EmptyState from '@/components/EmptyState.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { errorMessage } from '@/lib/api'
import { appealApi, appealFields, appealLabels } from '@/lib/appeal'
import { formatDateTime } from '@/lib/format'

const emit = defineEmits<{ evidence: [eventId: string] }>()
const rows = ref<AppealRecord[]>([])
const page = ref(1)
const total = ref(0)
const pending = ref(false)
const confirm = ref(false)
const choice = ref<{ row: AppealRecord, decision: 'approved' | 'rejected' }>()
const findings = { false_positive: '误判', uncertain: '证据不足', violation: '违规' }
const passes = ['signals', 'combined'] as const
async function load(next: number) {
  pending.value = true
  try {
    const data = await appealApi.list(next)
    rows.value = data.items
    total.value = data.total
    page.value = next
  }
  catch (err) { toast.error(errorMessage(err)) }
  finally { pending.value = false }
}
function ask(row: AppealRecord, decision: 'approved' | 'rejected') {
  choice.value = { row, decision }
  confirm.value = true
}
async function decide() {
  if (!choice.value || pending.value) return
  pending.value = true
  try {
    const result = await appealApi.decide(choice.value.row.id, choice.value.decision)
    toast.success(result.status === 'closed' ? '原封禁已失效' : '已处理申诉')
    confirm.value = false
    await load(1)
  }
  catch (err) { toast.error(errorMessage(err)) }
  finally { pending.value = false }
}
onMounted(() => load(1))
</script>

<template>
  <SettingGroup title="封禁申诉" description="待人工复核的排在前面。仅自动管控封禁，且两轮复核均以至少 95% 置信度确认误判时自动解封。">
    <template #action>
      <Button size="sm" variant="outline" :disabled="pending" @click="load(page)">
        <RefreshCw :class="pending ? 'animate-spin' : ''" />
        刷新
      </Button>
    </template>
    <div v-if="pending && !rows.length" class="space-y-3 px-6 py-5">
      <Skeleton v-for="i in 3" :key="i" class="h-10" />
    </div>
    <EmptyState v-else-if="!rows.length" :icon="Scale" title="没有申诉" description="被封禁的用户提交申诉后会显示在这里。" />
    <Accordion v-else type="single" collapsible>
      <AccordionItem v-for="row in rows" :key="row.id" :value="row.id" class="px-6">
        <AccordionTrigger class="items-center gap-4 hover:no-underline">
          <span class="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
            <span class="font-medium break-all">{{ row.name }}</span>
            <Badge v-if="row.status === 'manual'" class="bg-action/10 text-action">{{ appealLabels[row.status] }}</Badge>
            <Badge v-else variant="outline" class="font-normal">{{ row.status === 'approved' ? '已解封' : appealLabels[row.status] }}</Badge>
            <span class="text-muted-foreground text-xs font-normal tabular-nums sm:ml-auto">{{ formatDateTime(row.createdAt) }}</span>
          </span>
        </AccordionTrigger>
        <AccordionContent class="space-y-5 pb-5">
          <dl class="grid gap-4 sm:grid-cols-2">
            <div v-for="f in appealFields" :key="f.key" class="space-y-1">
              <dt class="text-muted-foreground text-xs">
                {{ f.label }}
              </dt>
              <dd class="break-words whitespace-pre-wrap">
                {{ row.form[f.key] || '—' }}
              </dd>
            </div>
          </dl>
          <div class="grid gap-3 sm:grid-cols-2">
            <template v-for="pass in passes" :key="pass">
              <div v-if="row.report[pass]" class="space-y-2 rounded-lg border p-4">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="font-medium">{{ pass === 'signals' ? '仅平台证据' : '结合申诉' }}</span>
                  <Badge variant="secondary">
                    {{ findings[row.report[pass].finding] }} · {{ (row.report[pass].confidence * 100).toFixed(1) }}%
                  </Badge>
                </div>
                <p class="text-muted-foreground font-mono text-xs break-all">
                  {{ row.report[pass].model }}
                </p>
                <p class="break-words">
                  {{ row.report[pass].reason }}
                </p>
              </div>
            </template>
          </div>
          <p v-if="row.report.note" class="text-muted-foreground">
            {{ row.report.note }}
          </p>
          <p class="text-muted-foreground font-mono text-xs break-all">
            用户 {{ row.userId }} · 申诉 {{ row.id }}
          </p>
          <div v-if="row.status === 'manual' || row.eventId" class="flex flex-wrap gap-2">
            <template v-if="row.status === 'manual'">
              <Button size="sm" @click="ask(row, 'approved')">
                解除封禁
              </Button>
              <Button size="sm" variant="outline" @click="ask(row, 'rejected')">
                维持封禁
              </Button>
            </template>
            <Button v-if="row.eventId" size="sm" variant="ghost" @click="emit('evidence', row.eventId)">
              <FileSearch />
              查看原始管控记录
            </Button>
          </div>
        </AccordionContent>
      </AccordionItem>
    </Accordion>
    <template v-if="total > 20" #footer>
      <DataPagination class="w-full" :page="page" :page-size="20" :total="total" :disabled="pending" @update:page="load" />
    </template>
  </SettingGroup>
  <ConfirmDialog v-model:open="confirm" :title="choice?.decision === 'approved' ? '解除本次封禁？' : '维持本次封禁？'" :description="'账号 ' + choice?.row.name + '，处理后将通知用户。'" :loading="pending" @confirm="decide" />
</template>
