<script setup lang="ts">
import type { PlanFormState, PlanPresetKey } from '@/lib/planForm'
import type { Plan, PlanSummary } from '@/lib/types'
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { Boxes, CircleAlert, Gauge, Loader2, Plus, RefreshCw, Settings2, Sparkles, Users } from '@lucide/vue'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { FieldError } from '@/components/ui/field'
import { Badge } from '@/components/ui/badge'
import UnitInput from '@/components/UnitInput.vue'
import { Alert, AlertAction, AlertDescription, AlertTitle } from '@/components/ui/alert'
import SettingRow from '@/components/settings/SettingRow.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SectionTabs from '@/components/settings/SectionTabs.vue'
import type { SectionTab } from '@/components/settings/SectionTabs.vue'
import { toast } from 'vue-sonner'
import MultiSelect from '@/components/MultiSelect.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { useCurrency } from '@/composables/useCurrency'
import { errorMessage, fieldErrors, isApiError, isVersionConflict } from '@/lib/api'
import { fetchAllPlans, modelsApi, plansApi } from '@/lib/endpoints'
import { buildPlanPayload, emptyPlanForm, emptyRuleForm, formFromPlan, MAX_RULES, PLAN_PRESETS, presetRules, PURCHASE_KINDS, ruleErrorKey, validatePlanForm } from '@/lib/planForm'
import { isIntegerMeter, meterLabel } from '@/lib/quota'
import { useAuthStore } from '@/stores/auth'
import RuleEditor from './RuleEditor.vue'

const props = defineProps<{
  /** Plan being edited; null = create. */
  plan: Plan | null
  activity?: boolean
  membership?: PlanSummary['membership']
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [plan: Plan, created: boolean] }>()

const auth = useAuthStore()
const { currency } = useCurrency()

const form = reactive<PlanFormState>(emptyPlanForm())
const errors = ref<Record<string, string>>({})
const formError = ref<string | null>(null)
const conflict = ref(false)
const saving = ref(false)
const reloading = ref(false)
const current = ref<Plan | null>(null)
const isEdit = computed(() => current.value !== null)
const levelOptions = computed(() => (props.membership?.levels ?? []).map((level, index) => ({
  value: String(index), label: `Lv.${index} ${level.name}`,
})))
const eligibleLevels = computed(() => levelOptions.value.filter(l => !form.memberLevels.length || form.memberLevels.includes(l.value)))
/** Edit only: also give the plan's active subscriptions the new model list. */
const syncModels = ref(false)
const syncLimits = ref(false)
const syncRules = ref(false)
const syncWeights = ref(false)

function reset(p: Plan | null) {
  tab.value = 'basic'
  current.value = p
  syncModels.value = false
  syncLimits.value = false
  syncRules.value = false
  syncWeights.value = false
  Object.assign(form, p ? formFromPlan(p) : emptyPlanForm())
  if (!p && props.activity) { form.hidden = true; form.stackable = true; form.durationN = 7; form.durationUnit = 'd' }
  errors.value = {}
  formError.value = null
  conflict.value = false
}
watch(open, (v) => {
  if (v)
    reset(props.plan)
})

// Load qualifying plans only when a condition is in use. Archived plans can
// still have live subscriptions and historical orders.
const purchasePlans = ref<Plan[]>([])
const loadingPlans = ref(false)
const planLoadError = ref('')
const needsPlans = computed(() => open.value && !props.activity && form.purchaseKind !== 'none')
watch(needsPlans, async (needed, _, onCleanup) => {
  if (!needed)
    return
  const ctrl = new AbortController()
  onCleanup(() => ctrl.abort())
  planLoadError.value = ''
  loadingPlans.value = true
  try {
    const items = await fetchAllPlans(undefined, ctrl.signal)
    if (!ctrl.signal.aborted)
      purchasePlans.value = items
  }
  catch (err) {
    if (!ctrl.signal.aborted)
      planLoadError.value = errorMessage(err)
  }
  finally {
    if (!ctrl.signal.aborted)
      loadingPlans.value = false
  }
})
const purchasePlanOptions = computed(() => purchasePlans.value
  .filter(p => p.id !== current.value?.id && (!p.hidden || form.purchasePlanIds.includes(p.id)))
  .map(p => ({
    value: p.id,
    label: p.name,
    hint: [p.group, p.status === 'archived' && '已下架', p.hidden && '活动套餐'].filter(Boolean).join(' · '),
  })))

// ---------- model options ----------
const allModels = ref<string[]>([])
const modelsLoading = ref(false)
onMounted(async () => {
  modelsLoading.value = true
  try {
    const res = auth.can('models.manage') ? await modelsApi.listAll() : await modelsApi.list()
    allModels.value = res.items.map(m => m.model).sort()
  }
  catch {
    // Free-text entry still works.
  }
  finally {
    modelsLoading.value = false
  }
})
const planModelOptions = computed(() => [...new Set([...allModels.value, ...form.models])].map(m => ({ value: m, label: m })))
/** A rule can only meter models the plan covers. */
const ruleModelOptions = computed(() => (form.models.length ? form.models : allModels.value))
const weightModelOptions = computed(() => [...new Set([...form.models, ...allModels.value])])

// ---------- duration ----------
const DURATION_UNITS = [{ v: 'h', label: '小时' }, { v: 'd', label: '天' }, { v: 'm', label: '分钟' }] as const
function setDurationUnit(v: unknown) {
  if (v === 'm' || v === 'h' || v === 'd')
    form.durationUnit = v
}

// ---------- rules ----------
/** Uid of the rule just added, shown expanded. */
const freshRule = ref<number | null>(null)
function takenIds(uid: number): string[] {
  return form.rules.filter(r => r.uid !== uid).map(r => r.id.trim())
}
function ruleErrors(i: number): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(errors.value)) {
    const m = ruleErrorKey(k)
    if (m && m.index === i)
      out[m.field] = v
  }
  return out
}
function clearRuleErrors() {
  errors.value = Object.fromEntries(Object.entries(errors.value).filter(([k]) => !ruleErrorKey(k)))
}
function addRule() {
  if (form.rules.length >= MAX_RULES)
    return
  const rule = emptyRuleForm(form.rules.map(r => r.id.trim()))
  freshRule.value = rule.uid
  form.rules.push(rule)
}
function removeRule(i: number) {
  form.rules.splice(i, 1)
  // Server error keys are positional; they no longer line up.
  clearRuleErrors()
}
function applyPreset(key: PlanPresetKey) {
  if (key === 'flow' && !isEdit.value) {
    Object.assign(form, {
      name: 'Flow 恒流',
      group: 'GPT Flow',
      listPrice: '49',
      durationN: 30,
      durationUnit: 'd',
      stackable: false,
      models: ['gpt-5.6-sol', 'gpt-6-astra', 'gpt-6-sol', 'gpt-6.1-sol', 'gpt-6.1-terra', 'gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6.3-astra', 'gpt-image-2', 'gpt-image-2.5-flare', 'gpt-image-2.5-sunburst', 'gpt-image-2.6-flare', 'gpt-image-2.6-sunburst'],
      description: '适合间歇开发和集中使用。开通即享 $100，每小时恢复 $0.31，最多储存 $100。满额期间暂停恢复。\n① 每 30 天补满至 $100，剩余额度不叠加。提前续费只延长有效期。\n② Sol 按 0.85 倍扣额，Terra 按 1.2 倍，Astra 和图片模型按 1 倍。\n③ 独立订阅，可搭配 GPT 加油包，不支持重置卡。',
    })
  }
  form.rules = presetRules(key)
  clearRuleErrors()
  toast.info('已填入预设规则', { description: '可继续修改上限、窗口与计量模型。' })
}

// ---------- errors ----------
const KNOWN = new Set([
  'purchaseRequirement', 'purchaseCount', 'memberLevels', 'levelLimits',
  'name', 'description', 'listPrice', 'duration', 'models', 'rules', 'stackable', 'allowFinishDepleted', 'group', 'stock', 'hidden',
  'allowWeeklyFlex', 'weeklyFlexTriggerBps', 'weeklyFlexBps', 'weeklyFlexCooldownDays',
])
const otherErrors = computed(() => Object.entries(errors.value).filter(([k]) => {
  if (KNOWN.has(k))
    return false
  const m = ruleErrorKey(k)
  // Rule errors render inside their rule editor when the rule exists.
  return !(m && m.index < form.rules.length)
}))

type Tab = 'basic' | 'models' | 'rules' | 'sync'
const tab = ref<Tab>('basic')
const tabs = computed<SectionTab<Tab>[]>(() => {
  const keys = Object.keys(errors.value)
  const mark = (bad: boolean) => (bad ? 'error' as const : null)
  const sync = syncModels.value || syncLimits.value || syncRules.value || syncWeights.value
  return [
    { value: 'basic', label: '基本信息', icon: Settings2, mark: mark(keys.some(k => KNOWN.has(k) && k !== 'models' && k !== 'rules')) },
    { value: 'models', label: '覆盖模型', icon: Boxes, mark: mark(keys.includes('models')) },
    { value: 'rules', label: '配额规则', icon: Gauge, mark: mark(keys.some(k => k === 'rules' || ruleErrorKey(k))) },
    ...(isEdit.value ? [{ value: 'sync' as const, label: '已有订阅', icon: Users, mark: sync ? 'dirty' as const : null }] : []),
  ]
})

function revealFirstError() {
  if (!tabs.value.find(t => t.value === tab.value)?.mark)
    tab.value = tabs.value.find(t => t.mark)?.value ?? tab.value
  void nextTick(() => {
    Array.from(document.querySelectorAll<HTMLElement>('#plan-form [role=alert]'))
      .find(el => el.offsetParent !== null)
      ?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  })
}

async function submit() {
  formError.value = null
  errors.value = validatePlanForm(form)
  if (Object.keys(errors.value).length > 0) {
    formError.value = '请修正标记的字段后再保存'
    revealFirstError()
    return
  }
  saving.value = true
  try {
    const body = buildPlanPayload(form)
    const saved = current.value
      ? await plansApi.update(current.value.id, { ...body, version: current.value.version, syncSubscriptionModels: syncModels.value, syncSubscriptionRules: syncRules.value, syncSubscriptionLimits: syncLimits.value, syncSubscriptionWeights: syncWeights.value })
      : await plansApi.create(body)
    toast.success(current.value ? '套餐已保存' : '套餐已创建')
    emit('saved', saved, !current.value)
    open.value = false
  }
  catch (err) {
    if (isVersionConflict(err)) {
      conflict.value = true
    }
    else if (isApiError(err) && err.status === 422) {
      errors.value = fieldErrors(err)
      formError.value = err.message
    }
    else {
      formError.value = errorMessage(err)
    }
    revealFirstError()
  }
  finally {
    saving.value = false
  }
}

async function reloadLatest() {
  if (!current.value)
    return
  reloading.value = true
  try {
    const id = current.value.id
    const latest = (await fetchAllPlans()).find(p => p.id === id)
    if (!latest) {
      formError.value = '套餐已不存在'
      return
    }
    reset(latest)
    toast.info('已加载最新数据，请重新修改后保存')
  }
  catch (err) {
    formError.value = errorMessage(err)
  }
  finally {
    reloading.value = false
  }
}
</script>

<template>
  <Sheet v-model:open="open">
    <SheetContent class="w-full gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[90vw] data-[side=right]:lg:max-w-5xl" @interact-outside="(e: Event) => saving && e.preventDefault()">
      <SheetHeader class="border-b">
        <SheetTitle>{{ isEdit ? `编辑套餐：${current?.name}` : '新建套餐' }}</SheetTitle>
        <SheetDescription>
          套餐由有效期、覆盖模型和配额规则组成。编辑时可选择将模型或额度上限同步给已开通的有效订阅。
        </SheetDescription>
      </SheetHeader>

      <form id="plan-form" class="bg-muted/30 flex-1 space-y-6 overflow-y-auto p-4 [--section-top:0px] sm:p-6" novalidate @submit.prevent="submit">
        <Alert v-if="conflict" variant="destructive">
          <CircleAlert />
          <AlertTitle>该套餐已被他人修改</AlertTitle>
          <AlertDescription>你的修改尚未保存。加载最新数据会丢弃当前表单中的修改。</AlertDescription>
          <AlertAction>
            <Button type="button" variant="outline" size="sm" :disabled="reloading" @click="reloadLatest">
              <RefreshCw :class="reloading ? 'animate-spin' : ''" />
              加载最新数据
            </Button>
          </AlertAction>
        </Alert>
        <Alert v-if="otherErrors.length" variant="destructive">
          <CircleAlert />
          <AlertDescription>
            <p v-for="[k, v] in otherErrors" :key="k">
              {{ k }}：{{ v }}
            </p>
          </AlertDescription>
        </Alert>

        <SectionTabs v-model="tab" :sections="tabs" label="套餐设置分组">
          <template #basic>
            <SettingGroup title="展示" description="用户在购买页看到的内容。">
              <SettingRow label="名称" for="plan-name" :error="errors.name">
                <Input id="plan-name" v-model="form.name" maxlength="100" required placeholder="例如：Pro 月度套餐" :aria-invalid="!!errors.name" />
              </SettingRow>
              <SettingRow label="分组" for="plan-group" :error="errors.group" description="同一分组内的套餐可以互相补差价升级，不同分组之间不能（例如「GPT」与「国模」）。购买页按分组展示；留空为未分组。">
                <Input id="plan-group" v-model="form.group" maxlength="50" placeholder="例如 GPT" :aria-invalid="!!errors.group" />
              </SettingRow>
              <SettingRow layout="stacked" label="描述" for="plan-desc" :error="errors.description" description="最多 2000 字。">
                <Textarea id="plan-desc" v-model="form.description" rows="4" maxlength="2000" placeholder="套餐包含的内容与适用场景" :aria-invalid="!!errors.description" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup title="售卖">
              <SettingRow label="售价" for="plan-price" :error="errors.listPrice" description="用户用余额购买或续费的价格。升级时从现在起开始新周期，旧套餐剩余天数按价值抵扣。留空或 0 表示不可购买，仅能通过兑换码或管理员开通。">
                <UnitInput id="plan-price" v-model="form.listPrice" inputmode="decimal" placeholder="不可购买" :prefix="currency?.symbol" :suffix="currency?.code" :aria-invalid="!!errors.listPrice" />
              </SettingRow>
              <SettingRow label="每份有效期" for="plan-duration" :error="errors.duration" description="开通 N 份即 N × 有效期；1 小时到 366 天。">
                <div class="flex gap-2">
                  <Input id="plan-duration" v-model="form.durationN" type="number" min="1" step="1" required class="min-w-16 tabular-nums" :aria-invalid="!!errors.duration" />
                  <Select :model-value="form.durationUnit" @update:model-value="setDurationUnit">
                    <SelectTrigger class="w-24 shrink-0" aria-label="有效期单位">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="u in DURATION_UNITS" :key="u.v" :value="u.v">
                        {{ u.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </SettingRow>
              <SettingRow label="剩余库存" for="plan-stock" :error="errors.stock" description="-1 表示不限量；0 为售罄。购买或活动领取成功后扣减库存。">
                <UnitInput id="plan-stock" v-model="form.stock" type="number" min="-1" step="1" suffix="份" :aria-invalid="!!errors.stock" />
              </SettingRow>
              <template v-if="!props.activity">
                <SettingRow label="购买条件" for="plan-requirement" description="在余额新购、续费和补差升级时检查。若同时限制星轨等级，需满足两项条件。">
                  <Select v-model="form.purchaseKind">
                    <SelectTrigger id="plan-requirement" class="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="(item, kind) in PURCHASE_KINDS" :key="kind" :value="kind">
                        {{ item.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </SettingRow>
                <SettingRow
                  v-if="form.purchaseKind !== 'none'" label="指定套餐" for="plan-purchase-plans"
                  :error="errors.purchaseRequirement || planLoadError"
                  :description="PURCHASE_KINDS[form.purchaseKind].hint"
                >
                  <MultiSelect id="plan-purchase-plans" v-model="form.purchasePlanIds" :options="purchasePlanOptions" :loading="loadingPlans" placeholder="搜索套餐名称或分组" empty-label="选择一款或多款套餐" />
                </SettingRow>
                <SettingRow v-if="form.purchaseKind === 'purchaseCount'" label="最低购买次数" for="plan-purchase-count" :error="errors.purchaseCount" description="达到后即可解锁，原套餐到期不影响已累计的次数。">
                  <UnitInput id="plan-purchase-count" v-model="form.purchaseCount" type="number" min="1" step="1" suffix="次" :aria-invalid="!!errors.purchaseCount" />
                </SettingRow>
              </template>
              <SettingRow v-if="!props.activity" layout="switch" label="弹性周额度" for="plan-weekly-flex" :error="errors.allowWeeklyFlex" description="仅限一条共享的 7 天会话金额规则，付费期须覆盖下次刷新。修改或关闭只影响后续开启。">
                <Switch id="plan-weekly-flex" v-model="form.allowWeeklyFlex" />
              </SettingRow>
              <template v-if="!props.activity && form.allowWeeklyFlex">
                <SettingRow label="开启门槛" for="plan-flex-trigger" :error="errors.weeklyFlexTriggerBps" description="本周已用额度达到基础周额度的这一比例时，用户可手动开启。填 80 表示用到 80% 即可开启，填 100 表示用完后才能开启。">
                  <UnitInput id="plan-flex-trigger" v-model="form.weeklyFlexTriggerPercent" inputmode="decimal" suffix="%" :aria-invalid="!!errors.weeklyFlexTriggerBps" />
                </SettingRow>
                <SettingRow label="最多提前使用" for="plan-flex-percent" :error="errors.weeklyFlexBps" description="按基础周额度计算，下周只扣除实际提前使用的额度。可填 0.01% 至 99.99%。">
                  <UnitInput id="plan-flex-percent" v-model="form.weeklyFlexPercent" inputmode="decimal" suffix="%" :aria-invalid="!!errors.weeklyFlexBps" />
                </SettingRow>
                <SettingRow label="冷却时间" for="plan-flex-cooldown" :error="errors.weeklyFlexCooldownDays" description="同一账号的所有套餐共用冷却。按本次开启的套餐计时，冷却结束后仍需满足窗口条件。">
                  <UnitInput id="plan-flex-cooldown" v-model="form.weeklyFlexCooldownDays" type="number" min="1" max="366" step="1" suffix="天" :aria-invalid="!!errors.weeklyFlexCooldownDays" />
                </SettingRow>
              </template>
              <SettingRow layout="switch" label="用尽后允许结束订阅" for="plan-finish" description="对现有和新订阅生效。仅当所有适用模型都已无法使用且到期前不会恢复时，用户可主动结束订阅，再按新购办理。用户组福利除外。">
                <Switch id="plan-finish" v-model="form.allowFinishDepleted" />
              </SettingRow>
              <SettingRow layout="switch" label="可叠加" for="plan-stackable" :description="form.stackable ? '每次开通（余额购买、兑换或管理员开通）都会生成一份新的独立订阅，额度相互叠加。' : '用户已有该套餐的有效订阅时，再次开通（含余额续费）只会延长现有订阅的到期时间，额度不叠加；用户也可以从其他套餐补差价升级到该套餐。'">
                <Switch id="plan-stackable" v-model="form.stackable" :disabled="props.activity" />
              </SettingRow>
              <SettingRow layout="switch" label="仅用于活动" for="plan-hidden" description="在活动套餐中管理，购买页不展示。改为活动套餐会清除星轨等级和分级额度设置。">
                <Switch id="plan-hidden" v-model="form.hidden" :disabled="props.activity" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup v-if="!props.activity && !form.hidden" title="星轨会员" description="以结算时的会员等级为准。之后升降级不影响已购订阅，管理员发放和兑换码使用基础额度。">
              <p v-if="!membership?.enabled" class="text-muted-foreground px-6 py-4 text-sm">
                星轨计划未开启。已设等级限制的套餐暂不可购买，其他套餐按基础额度发放。
              </p>
              <template v-if="levelOptions.length">
                <SettingRow label="可购买等级" for="plan-member-levels" :error="errors.memberLevels" description="留空允许全部等级。选择多个等级时，符合其中任意一级即可。">
                  <MultiSelect id="plan-member-levels" v-model="form.memberLevels" :options="levelOptions" placeholder="搜索等级" empty-label="全部等级" />
                </SettingRow>
                <SettingRow
                  layout="switch" label="分级额度" for="plan-tiered" :error="errors.levelLimits"
                  :description="form.stackable ? '按等级填写每份的最终上限，留空沿用基础额度。保存时只保留可购买等级的设置。' : '仅可叠加的套餐支持按等级发放独立额度。'"
                >
                  <Switch id="plan-tiered" v-model="form.tiered" :disabled="!form.stackable" />
                </SettingRow>
                <div v-if="form.stackable && form.tiered" class="overflow-x-auto px-6 py-4">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead class="w-1/3">
                          星轨等级
                        </TableHead>
                        <TableHead v-for="r in form.rules" :key="r.uid" class="min-w-36 pb-2">
                          {{ r.label || r.id || '未命名规则' }}
                          <span class="text-muted-foreground block text-xs font-normal">{{ meterLabel(r.meter) }} · 基础 {{ r.limit || '未设置' }}</span>
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      <TableRow v-for="level in eligibleLevels" :key="level.value">
                        <TableCell class="font-medium">
                          {{ level.label }}
                        </TableCell>
                        <TableCell v-for="r in form.rules" :key="r.uid">
                          <Input
                            v-model="r.levelLimits[level.value]" class="max-w-52 tabular-nums" :inputmode="isIntegerMeter(r.meter) ? 'numeric' : 'decimal'"
                            :placeholder="r.limit || '沿用基础额度'" :aria-label="`${level.label} ${r.label || r.id} 上限`"
                          />
                        </TableCell>
                      </TableRow>
                    </TableBody>
                  </Table>
                </div>
              </template>
            </SettingGroup>
          </template>

          <template #models>
            <SettingGroup title="覆盖模型">
              <SettingRow layout="stacked" label="模型" for="plan-models" :error="errors.models" description="订阅只覆盖这些逻辑模型的请求；留空表示全部模型。未覆盖的模型照常从钱包扣费。可输入列表外的模型名。">
                <MultiSelect id="plan-models" v-model="form.models" :options="planModelOptions" :loading="modelsLoading" allow-custom empty-label="全部模型" placeholder="搜索或输入模型名" />
              </SettingRow>
            </SettingGroup>
          </template>

          <template #rules>
            <SettingGroup description="所有适用规则都未超限时，请求才使用套餐额度（不扣钱包）。规则按其计量与窗口独立统计；失败的请求不计入。额度用完后是阻断（429）还是改用钱包按量计费，由用户在「钱包与订阅」中自行设置（默认阻断），API Key 也可单独覆盖。">
              <template #title>
                配额规则
                <Badge variant="secondary" class="tabular-nums">
                  {{ form.rules.length }} / {{ MAX_RULES }}
                </Badge>
              </template>
              <template #action>
                <DropdownMenu>
                  <DropdownMenuTrigger as-child>
                    <Button type="button" variant="outline" size="sm">
                      <Sparkles />
                      使用预设
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" class="w-80">
                    <DropdownMenuLabel>预设会替换当前规则</DropdownMenuLabel>
                    <DropdownMenuItem v-for="p in PLAN_PRESETS" :key="p.key" class="flex-col items-start gap-0.5" @select="applyPreset(p.key)">
                      <span class="font-medium">{{ p.label }}</span>
                      <span class="text-muted-foreground text-xs">{{ p.description }}</span>
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </template>
              <FieldError v-if="errors.rules" class="px-6 py-4">
                {{ errors.rules }}
              </FieldError>
              <RuleEditor
                v-for="(r, i) in form.rules"
                :key="r.uid"
                v-model:rule="form.rules[i]!"
                :index="i"
                :errors="ruleErrors(i)"
                :taken-ids="takenIds(r.uid)"
                :model-options="ruleModelOptions"
                :weight-model-options="weightModelOptions"
                :can-remove="form.rules.length > 1"
                :default-open="r.uid === freshRule || (!isEdit && form.rules.length === 1)"
                @remove="removeRule(i)"
              />
              <template #footer>
                <Button type="button" variant="outline" size="sm" :disabled="form.rules.length >= MAX_RULES" @click="addRule">
                  <Plus />
                  添加规则
                </Button>
              </template>
            </SettingGroup>
          </template>

          <template v-if="isEdit" #sync>
            <SettingGroup title="同步到已有订阅" description="默认只影响之后的新订阅。开启的项目会在保存时更新这个套餐现有的有效订阅，已用额度、刷新时间和到期时间都会保留。">
              <SettingRow layout="switch" label="模型列表" for="plan-sync-models" data-testid="plan-sync-models" description="现有的有效订阅也改用新的模型列表，例如新加的模型老用户也能用；配额规则不变。">
                <Switch id="plan-sync-models" v-model="syncModels" />
              </SettingRow>
              <SettingRow layout="switch" label="补充新增的额度规则" for="plan-sync-rules" description="按规则 ID 补入有效订阅缺少的规则，保留原有规则。新增规则从同步后开始计量，不追溯历史；重复同步不会清零。新增模型时请同时开启模型列表同步。">
                <Switch id="plan-sync-rules" v-model="syncRules" />
              </SettingRow>
              <SettingRow layout="switch" label="额度上限" for="plan-sync-limits" data-testid="plan-sync-limits" description="将同 ID、同计量和窗口规则的上限同步给有效订阅。已按星轨等级发放专属额度的订阅会跳过。">
                <Switch id="plan-sync-limits" v-model="syncLimits" />
              </SettingRow>
              <SettingRow layout="switch" label="模型倍率" for="plan-sync-weights" description="新倍率对有效订阅的后续用量生效。">
                <Switch id="plan-sync-weights" v-model="syncWeights" />
              </SettingRow>
            </SettingGroup>
          </template>
        </SectionTabs>
      </form>

      <SheetFooter class="border-t sm:flex-row sm:items-center sm:justify-end">
        <p v-if="formError" class="text-destructive mr-auto text-xs" role="alert">
          {{ formError }}
        </p>
        <Button type="button" variant="outline" :disabled="saving" @click="open = false">
          取消
        </Button>
        <Button type="submit" form="plan-form" :disabled="saving || conflict">
          <Loader2 v-if="saving" class="animate-spin" />
          {{ isEdit ? '保存' : '创建' }}
        </Button>
      </SheetFooter>
    </SheetContent>
  </Sheet>
</template>
