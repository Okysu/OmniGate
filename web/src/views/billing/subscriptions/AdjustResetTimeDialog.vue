<script setup lang="ts">
import type { Plan, ResetCardKind, Subscription } from '@/lib/types'
import type { TargetMode } from '@/lib/subscriptionBulk'
import type { ResetTimeForm } from '@/lib/resetTime'
import { computed, ref, watch } from 'vue'
import { Clock3, Loader2 } from '@lucide/vue'
import { toast } from 'vue-sonner'
import DateTimePicker from '@/components/DateTimePicker.vue'
import FormField from '@/components/FormField.vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useDryRun } from '@/composables/useDryRun'
import { errorMessage, isApiError } from '@/lib/api'
import { emptyAudience } from '@/lib/audience'
import { plansApi } from '@/lib/endpoints'
import { canAdjustReset, resetTimeBody, resetTimeLabel } from '@/lib/resetTime'
import { bodyKey, buildTarget, targetIsEmpty } from '@/lib/subscriptionBulk'
import BulkTargetFields from './BulkTargetFields.vue'
import DryRunPreview from './DryRunPreview.vue'

const props = defineProps<{
  selected: Subscription[]
  single?: Subscription | null
  plans: Plan[]
  initialPlanId?: string
  initialUserId?: string
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: [] }>()
const mode = ref<TargetMode>('selected')
const planIds = ref<string[]>([])
const groupIds = ref<string[]>([])
const audience = ref(emptyAudience())
const saving = ref(false)
const error = ref('')
const targets = computed(() => props.single ? [props.single] : props.selected)
const kindLabels: Record<ResetCardKind, string> = { '5h': '5 小时额度', 'weekly': '周额度（7 天）', 'both': '5 小时和周额度' }
const kinds = computed<ResetCardKind[]>(() => {
  const available: ResetCardKind[] = ['5h', 'weekly']
  // Plan filters operate on historical snapshots, which can differ from today's templates.
  const choices = mode.value === 'plan' ? available : available.filter(k => targets.value.some(s => s.rules.some(r => canAdjustReset(r.window, k))))
  return choices.length === 2 ? [...choices, 'both'] : choices
})
function initialForm(): ResetTimeForm {
  return { kind: 'weekly', mode: 'fixed', fixed: '', includeUnstarted: false, amount: 1, unit: 'h', note: '' }
}
const form = ref(initialForm())
const singleRules = computed(() => props.single?.rules.filter(r => canAdjustReset(r.window, form.value.kind)) ?? [])

watch(open, (value) => {
  if (!value)
    return
  mode.value = targets.value.length ? 'selected' : 'plan'
  planIds.value = props.initialPlanId ? [props.initialPlanId] : []
  groupIds.value = []
  audience.value = { ...emptyAudience(), userIds: props.initialUserId ? [props.initialUserId] : [] }
  form.value = { ...initialForm(), kind: kinds.value[0] ?? 'weekly' }
  error.value = ''
})
watch(kinds, (choices) => {
  if (choices.length && !choices.includes(form.value.kind))
    form.value.kind = choices[0]!
})
const body = computed(() => {
  const target = buildTarget(props.single ? 'selected' : mode.value, targets.value.map(s => s.id), planIds.value, groupIds.value, audience.value)
  if (targetIsEmpty(target) || !kinds.value.includes(form.value.kind))
    return null
  return resetTimeBody(target, form.value)
})
const dry = useDryRun(body, b => bodyKey({ ...b, note: '' }), b => plansApi.adjustResetTime(b, { dryRun: true }), open)
const preview = computed(() => dry.ready.value ? dry.preview.value?.result : null)
const canSubmit = computed(() => !saving.value && !!preview.value?.previewKey && preview.value.affected > 0)
watch(body, () => { error.value = '' })
async function submit() {
  if (!canSubmit.value || !body.value || !preview.value)
    return
  saving.value = true
  error.value = ''
  try {
    const res = await plansApi.adjustResetTime({ ...body.value, previewKey: preview.value.previewKey })
    toast.success(`已调整 ${res.affected} 份订阅的 ${res.changedRules} 个重置时间`)
    emit('done')
    open.value = false
  }
  catch (err) {
    error.value = errorMessage(err)
    if (isApiError(err) && err.code === 'reset_preview_changed')
      await dry.refresh()
  }
  finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="max-h-[92svh] overflow-y-auto sm:max-w-2xl" data-testid="adjust-reset-time-dialog">
      <DialogHeader>
        <DialogTitle>调整重置时间</DialogTitle>
        <DialogDescription>只调整当前窗口，已用额度和有效期保持不变。重置后首次使用时按原周期重新计时。</DialogDescription>
      </DialogHeader>
      <form id="adjust-reset-time-form" class="min-w-0 space-y-4" @submit.prevent="submit">
        <BulkTargetFields
          v-model:filter="audience" v-model:mode="mode" v-model:plan-ids="planIds" v-model:group-ids="groupIds"
          :selected-count="selected.length" :plans="plans" :single="single" id-prefix="reset-time"
          :ends-at-label="single ? `${resetTimeLabel(single.endsAt)}（北京）` : undefined"
        />
        <p v-if="!kinds.length" role="status" class="text-muted-foreground text-sm">
          所选订阅不含 5 小时或 7 天会话额度。
        </p>
        <template v-else>
          <div class="grid grid-cols-2 gap-3">
            <FormField label="额度窗口" for="reset-time-kind" required>
              <Select v-model="form.kind">
                <SelectTrigger id="reset-time-kind" class="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="k in kinds" :key="k" :value="k">
                    {{ kindLabels[k] }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </FormField>
            <FormField label="调整方式" for="reset-time-method" required>
              <Select v-model="form.mode">
                <SelectTrigger id="reset-time-method" class="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="fixed">
                    指定时间
                  </SelectItem>
                  <SelectItem value="earlier">
                    提前
                  </SelectItem>
                  <SelectItem value="later">
                    延后
                  </SelectItem>
                </SelectContent>
              </Select>
            </FormField>
          </div>
          <div v-if="singleRules.length" class="text-muted-foreground space-y-1 text-xs tabular-nums">
            <p v-for="r in singleRules" :key="r.id">
              {{ r.label || r.id }} · 已用 {{ r.used }} / {{ r.limit }} · 当前重置时间（北京）{{ resetTimeLabel(r.resetsAt) }}
            </p>
          </div>
          <template v-if="form.mode === 'fixed'">
            <FormField for="reset-time-at" label="新重置时间（北京时间）" required hint="应晚于当前时间且早于订阅到期时间。">
              <DateTimePicker id="reset-time-at" v-model="form.fixed" seconds future time-zone="Asia/Shanghai" default-time="00:00:00" required />
            </FormField>
            <div class="flex items-start gap-2">
              <Checkbox id="reset-time-unstarted" v-model="form.includeUnstarted" />
              <Label for="reset-time-unstarted" class="leading-5">
                包含尚未开始的窗口，立即以零用量开启并在指定时间重置
              </Label>
            </div>
          </template>
          <FormField v-else label="调整时长" for="reset-time-amount" required hint="从各窗口原定的重置时间开始计算。尚未开始的窗口会跳过。">
            <div class="flex gap-2">
              <Input id="reset-time-amount" v-model="form.amount" type="number" min="1" step="1" required />
              <Select v-model="form.unit">
                <SelectTrigger aria-label="时长单位" class="w-28">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="m">
                    分钟
                  </SelectItem>
                  <SelectItem value="h">
                    小时
                  </SelectItem>
                  <SelectItem value="d">
                    天
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <p v-if="!body" role="alert" class="text-destructive text-xs">
              请输入正整数，最长 366 天。
            </p>
          </FormField>
          <FormField label="备注（可选）" for="reset-time-note">
            <Textarea id="reset-time-note" v-model="form.note" maxlength="200" rows="2" placeholder="调整原因将写入审计日志" />
          </FormField>
          <DryRunPreview
            :idle="!body" :loading="dry.loading.value" :ready="dry.ready.value"
            :affected="preview?.affected ?? null" :error="dry.error.value"
            :format="n => n ? `将调整 ${n} 份订阅，共 ${preview?.changedRules} 个窗口` : '没有需要调整的窗口'"
            @retry="dry.refresh"
          />
          <div v-if="preview" class="space-y-2 text-xs">
            <div v-if="preview.noMatchingRule || preview.unstarted || preview.outOfRange || preview.unchanged" class="text-muted-foreground flex flex-wrap gap-x-3 gap-y-1" role="status">
              <span v-if="preview.noMatchingRule">{{ preview.noMatchingRule }} 份订阅无匹配窗口</span>
              <span v-if="preview.unstarted">{{ preview.unstarted }} 个窗口尚未开启</span>
              <span v-if="preview.outOfRange" class="text-warning">{{ preview.outOfRange }} 个窗口的目标时间已过或达到订阅到期时间，已跳过</span>
              <span v-if="preview.unchanged">{{ preview.unchanged }} 个窗口时间相同</span>
            </div>
            <div v-if="preview.changes.length" class="max-h-56 overflow-auto rounded-lg border">
              <table class="w-full text-left whitespace-nowrap tabular-nums">
                <thead class="bg-muted sticky top-0">
                  <tr>
                    <th class="px-3 py-2 font-medium">
                      用户 / 套餐
                    </th>
                    <th class="px-3 py-2 font-medium">
                      额度窗口
                    </th>
                    <th class="px-3 py-2 font-medium">
                      原时间（北京）
                    </th>
                    <th class="px-3 py-2 font-medium">
                      新时间（北京）
                    </th>
                  </tr>
                </thead>
                <tbody class="divide-y">
                  <tr v-for="row in preview.changes" :key="row.subscriptionId + '/' + row.ruleId">
                    <td class="px-3 py-2">
                      {{ row.userName }}
                      <div class="text-muted-foreground">
                        {{ row.planName }}
                      </div>
                    </td>
                    <td class="px-3 py-2">
                      {{ row.label }}
                    </td>
                    <td class="text-muted-foreground px-3 py-2">
                      {{ resetTimeLabel(row.before) }}
                    </td>
                    <td class="px-3 py-2 font-medium">
                      {{ resetTimeLabel(row.after) }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-if="preview.changedRules > preview.changes.length" class="text-muted-foreground">
              仅展示前 {{ preview.changes.length }} 个窗口，确认后将调整全部 {{ preview.changedRules }} 个窗口。
            </p>
          </div>
        </template>
        <p v-if="error" role="alert" class="text-destructive text-sm">
          {{ error }}
        </p>
      </form>
      <DialogFooter>
        <Button variant="outline" :disabled="saving" @click="open = false">
          取消
        </Button>
        <Button type="submit" form="adjust-reset-time-form" :disabled="!canSubmit">
          <Loader2 v-if="saving" class="animate-spin" />
          <Clock3 v-else />
          确认调整
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
