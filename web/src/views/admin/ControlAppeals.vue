<script setup lang="ts">
import type { AppealRecord } from '@/lib/appeal'
import { onMounted, ref } from 'vue'
import { toast } from 'vue-sonner'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { errorMessage } from '@/lib/api'
import { appealApi, appealFields, appealLabels } from '@/lib/appeal'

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
  <div class="space-y-3">
    <div class="flex items-center justify-between gap-3">
      <p class="text-muted-foreground text-sm">
        共 {{ total }} 条，待人工复核优先。仅自动管控封禁且两轮复核均以至少 95% 置信度确认误判时自动解封。
      </p>
      <Button size="sm" variant="outline" :disabled="pending" @click="load(page)">
        刷新
      </Button>
    </div>
    <Card v-for="row in rows" :key="row.id" class="py-0">
      <CardContent class="p-4">
        <details class="text-sm">
          <summary class="cursor-pointer break-all">
            <span class="font-medium">{{ row.name }}</span> · {{ new Date(row.createdAt).toLocaleString() }} · {{ row.status === 'approved' ? '已解封' : appealLabels[row.status] }}
          </summary>
          <div class="mt-4 space-y-4 break-all">
            <p class="text-muted-foreground text-xs">
              用户 {{ row.userId }} · 申诉 {{ row.id }}
            </p>
            <dl class="grid gap-3">
              <div v-for="f in appealFields" :key="f.key">
                <dt class="text-muted-foreground">
                  {{ f.label }}
                </dt>
                <dd class="whitespace-pre-wrap">
                  {{ row.form[f.key] || '—' }}
                </dd>
              </div>
            </dl>
            <div class="bg-muted space-y-2 rounded-lg p-3">
              <Button v-if="row.eventId" size="sm" variant="outline" @click="emit('evidence', row.eventId)">
                查看原始管控记录
              </Button>
              <template v-for="pass in passes" :key="pass">
                <div v-if="row.report[pass]">
                  <p class="font-medium">
                    {{ pass === 'signals' ? '仅平台证据' : '结合申诉' }} · {{ row.report[pass].model }} · {{ findings[row.report[pass].finding] }} · {{ (row.report[pass].confidence * 100).toFixed(1) }}%
                  </p>
                  <p>{{ row.report[pass].reason }}</p>
                </div>
              </template>
              <p>{{ row.report.note }}</p>
            </div>
            <div v-if="row.status === 'manual'" class="flex gap-2">
              <Button size="sm" @click="ask(row, 'approved')">
                解除封禁
              </Button>
              <Button size="sm" variant="outline" @click="ask(row, 'rejected')">
                维持封禁
              </Button>
            </div>
          </div>
        </details>
      </CardContent>
    </Card>
    <div v-if="total > 20" class="flex justify-end gap-2">
      <Button variant="outline" :disabled="pending || page <= 1" @click="load(page - 1)">
        上一页
      </Button>
      <Button variant="outline" :disabled="pending || page * 20 >= total" @click="load(page + 1)">
        下一页
      </Button>
    </div>
    <ConfirmDialog v-model:open="confirm" :title="choice?.decision === 'approved' ? '解除本次封禁？' : '维持本次封禁？'" :description="'账号 ' + choice?.row.name + '，处理后将通知用户。'" :loading="pending" @confirm="decide" />
  </div>
</template>
