<script setup lang="ts">
import type { ReferralBinding, User } from '@/lib/types'
import { computed, ref, watch } from 'vue'
import { ChevronsUpDown, Loader2, RefreshCw, UserPlus } from '@lucide/vue'
import { toast } from 'vue-sonner'
import FormField from '@/components/FormField.vue'
import UserPicker from '@/components/UserPicker.vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Textarea } from '@/components/ui/textarea'
import { useCurrency } from '@/composables/useCurrency'
import { errorMessage, isApiError } from '@/lib/api'
import { billingApi } from '@/lib/endpoints'
import { formatDateTime } from '@/lib/format'
import { formatRate } from '@/lib/referral'

const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: [] }>()
const { money } = useCurrency()
const roles = [
  { key: 'inviter', label: '邀请人（获得返利）' },
  { key: 'invitee', label: '受邀人（充值用户）' },
] as const
type Role = (typeof roles)[number]['key']
const selected = ref<Record<Role, string[]>>({ inviter: [], invitee: [] })
const names = ref<Record<Role, string>>({ inviter: '', invitee: '' })
const picking = ref<Role | null>(null)
const backfill = ref(false)
const note = ref('')
const preview = ref<ReferralBinding | null>(null)
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const refresh = ref(0)
const input = computed(() => {
  const inviterId = selected.value.inviter[0]
  const inviteeId = selected.value.invitee[0]
  return inviterId && inviteeId ? { inviterId, inviteeId, backfill: backfill.value } : null
})
const canSave = computed(() => !!preview.value?.previewKey && (!preview.value.alreadyBound || preview.value.items.length > 0) && !saving.value && !loading.value)
function pick(role: Role, user: User | null) {
  names.value[role] = user?.displayName ?? ''
  picking.value = null
}
watch(open, () => {
  picking.value = null
  selected.value = { inviter: [], invitee: [] }
  names.value = { inviter: '', invitee: '' }
  note.value = ''
  backfill.value = false
})
watch([input, refresh, open], async ([body], _, onCleanup) => {
  preview.value = null
  error.value = ''
  loading.value = false
  if (!body || !open.value)
    return
  if (body.inviterId === body.inviteeId) {
    error.value = '请选择不同的邀请人和受邀人。'
    return
  }
  const ctrl = new AbortController()
  onCleanup(() => ctrl.abort())
  loading.value = true
  try {
    const result = await billingApi.previewReferralBinding(body, ctrl.signal)
    if (!ctrl.signal.aborted)
      preview.value = result
  }
  catch (err) {
    if (!ctrl.signal.aborted)
      error.value = errorMessage(err)
  }
  finally {
    if (!ctrl.signal.aborted)
      loading.value = false
  }
})
async function submit() {
  if (!canSave.value || !input.value || !preview.value)
    return
  saving.value = true
  error.value = ''
  try {
    const res = await billingApi.bindReferral({ ...input.value, previewKey: preview.value.previewKey, note: note.value.trim() })
    toast.success(res.items.length ? `已向 ${res.inviterName} 补发 ${res.items.length} 笔返利，合计 ${money(res.total)}` : '邀请关系已补绑定')
    emit('done')
    open.value = false
  }
  catch (err) {
    error.value = errorMessage(err)
    if (isApiError(err) && err.status === 409)
      preview.value = null
  }
  finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog :open="open" @update:open="value => { if (!saving) open = value }">
    <DialogContent class="max-h-[92svh] overflow-y-auto sm:max-w-2xl" :show-close-button="!saving" data-testid="bind-referral-dialog">
      <DialogHeader>
        <DialogTitle>补绑定与补发</DialogTitle>
        <DialogDescription>适用于注册时漏用邀请链接的用户。绑定后，受邀人今后符合条件的充值会给邀请人返利。已有邀请人不能更换。</DialogDescription>
      </DialogHeader>
      <div class="grid min-w-0 gap-3 sm:grid-cols-2">
        <FormField v-for="role in roles" :key="role.key" :label="role.label" :for="`pick-${role.key}`" required>
          <Popover :open="picking === role.key" @update:open="value => picking = value ? role.key : null">
            <PopoverTrigger as-child>
              <Button :id="`pick-${role.key}`" variant="outline" class="w-full min-w-0 justify-between" :disabled="saving">
                <span class="truncate">{{ names[role.key] || selected[role.key][0] || '选择用户' }}</span>
                <ChevronsUpDown class="text-muted-foreground" />
              </Button>
            </PopoverTrigger>
            <PopoverContent align="start" class="w-80 max-w-[90vw]">
              <UserPicker v-model="selected[role.key]" :multiple="false" @pick="user => pick(role.key, user)" />
            </PopoverContent>
          </Popover>
        </FormField>
      </div>
      <div class="flex items-start gap-2">
        <Checkbox id="backfill-referral" v-model="backfill" :disabled="saving" />
        <div class="space-y-1">
          <Label for="backfill-referral">同时补发历史充值返利</Label>
          <p class="text-muted-foreground text-xs leading-relaxed">
            按当前规则逐笔核算受邀人的余额兑换码充值，跳过已返利记录。补发到账后会检查星火计划奖励。
          </p>
        </div>
      </div>
      <div v-if="loading" class="text-muted-foreground flex items-center gap-2 text-sm" role="status">
        <Loader2 class="size-4 animate-spin" />正在核对邀请关系和充值记录
      </div>
      <div v-if="preview" class="min-w-0 space-y-3 rounded-lg border p-3 text-sm" aria-live="polite">
        <div class="space-y-1 break-all">
          <p><strong>{{ preview.inviterName }}</strong> {{ preview.alreadyBound ? '已是' : '将成为' }} <strong>{{ preview.inviteeName }}</strong> 的邀请人</p>
          <p class="text-muted-foreground text-xs">
            {{ preview.enabled ? `当前返利比例 ${formatRate(preview.rate)}，单笔最低充值 ${money(preview.minRecharge)}` : '当前返利未开启，仅记录邀请关系。' }}
          </p>
        </div>
        <template v-if="preview.backfill">
          <div class="flex flex-wrap items-baseline justify-between gap-2">
            <p>可补发 {{ preview.items.length }} 笔</p>
            <strong class="text-lg tabular-nums">合计 {{ money(preview.total) }}</strong>
          </div>
          <div v-if="preview.items.length" class="max-h-48 overflow-auto rounded-md border">
            <table class="w-full text-left text-xs whitespace-nowrap tabular-nums">
              <thead class="bg-muted sticky top-0">
                <tr>
                  <th class="px-3 py-2 font-medium">
                    充值时间
                  </th>
                  <th class="px-3 py-2 text-right font-medium">
                    充值金额
                  </th>
                  <th class="px-3 py-2 text-right font-medium">
                    补发返利
                  </th>
                </tr>
              </thead>
              <tbody class="divide-y">
                <tr v-for="item in preview.items" :key="item.redemptionId">
                  <td class="px-3 py-2">
                    {{ formatDateTime(item.rechargedAt) }}
                  </td>
                  <td class="px-3 py-2 text-right">
                    {{ money(item.recharge) }}
                  </td>
                  <td class="px-3 py-2 text-right font-medium">
                    {{ money(item.rebate) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p class="text-muted-foreground text-xs">
            已跳过 {{ preview.alreadyPaid }} 笔已到账返利和 {{ preview.ineligible }} 笔不符合当前规则的充值。
          </p>
        </template>
        <p v-else class="text-muted-foreground text-xs">
          {{ preview.alreadyBound ? '双方已绑定。如需核对历史充值，请勾选补发。' : '本次仅补绑定，不补发历史返利。' }}
        </p>
      </div>
      <FormField label="备注（可选）" for="referral-note">
        <Textarea id="referral-note" v-model="note" :disabled="saving" maxlength="200" rows="2" placeholder="核实依据将写入审计日志" />
      </FormField>
      <div v-if="error" class="flex items-center gap-2" role="alert">
        <p class="text-destructive flex-1 text-sm">
          {{ error }}
        </p>
        <Button variant="outline" size="sm" @click="refresh++">
          <RefreshCw />重新预览
        </Button>
      </div>
      <DialogFooter>
        <Button variant="outline" :disabled="saving" @click="open = false">
          取消
        </Button>
        <Button :disabled="!canSave" @click="submit">
          <Loader2 v-if="saving" class="animate-spin" />
          <UserPlus v-else />
          {{ preview?.items.length ? (preview.alreadyBound ? '确认补发' : '确认绑定并补发') : (preview?.alreadyBound ? '无需重复绑定' : '确认补绑定') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
