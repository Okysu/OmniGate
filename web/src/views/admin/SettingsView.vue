<script setup lang="ts">
import { DEFAULT_SITE_NAME } from '@/lib/site'
import type { SettingsForm } from '@/lib/settingsForm'
import type { SectionTab } from '@/components/settings/SectionTabs.vue'
import type { SettingsResponse, SettingsSection } from '@/lib/types'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { useEventListener } from '@vueuse/core'
import { CircleAlert, Dices, Globe, KeyRound, Lock, Mail, Network, RefreshCw, Send, UserPlus, Wallet, Waypoints } from '@lucide/vue'
import ChoiceCards from '@/components/ChoiceCards.vue'
import { toast } from 'vue-sonner'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import ErrorState from '@/components/ErrorState.vue'
import PageHeader from '@/components/PageHeader.vue'
import UnitInput from '@/components/UnitInput.vue'
import SectionTabs from '@/components/settings/SectionTabs.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import AnnouncementBanner from '@/components/layout/AnnouncementBanner.vue'
import { Alert, AlertAction, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { DOCS_URL } from '@/config/nav'
import { useCurrency } from '@/composables/useCurrency'
import { errorMessage, fieldErrors, isApiError, isVersionConflict } from '@/lib/api'
import { settingsApi } from '@/lib/endpoints'
import { isAbortError } from '@/lib/query'
import {
  buildResetPatch,
  buildSectionPatch,
  DEFAULT_SETTINGS,
  FIELD_LABELS,
  formFieldOfKey,
  formFromSettings,
  isSectionDirty,
  LIMITS,
  normalizeErrorKeys,
  readonlyEntries,
  REGISTRATION_DESCRIPTIONS,
  REGISTRATION_LABELS,
  REGISTRATION_MODES,
  SECTION_TITLES,
  SECTIONS,
  sectionFromSettings,
  SMTP_DEFAULT_PORTS,
  SMTP_SECURITY,
  SMTP_SECURITY_HINTS,
  SMTP_SECURITY_LABELS,
  sourceOf,
  validateSection,
} from '@/lib/settingsForm'
import { isValidAmount } from '@/lib/money'
import { useSystemStore } from '@/stores/system'
import RetryOnPicker from '@/components/RetryOnPicker.vue'
import DomainTagsInput from './settings/DomainTagsInput.vue'
import SettingField from './settings/SettingField.vue'
import SettingsCard from './settings/SettingsCard.vue'
import GatewayRoutesCard from './settings/GatewayRoutesCard.vue'
import SmtpTestDialog from './settings/SmtpTestDialog.vue'
import LotterySettings from './settings/LotterySettings.vue'
import AffinityCard from './settings/AffinityCard.vue'
import { useAuthStore } from '@/stores/auth'

const system = useSystemStore()
const auth = useAuthStore()
const { currency, money } = useCurrency()

const data = ref<SettingsResponse | null>(null)
const form = ref<SettingsForm>(formFromSettings(DEFAULT_SETTINGS))
const loadError = ref<unknown>(null)
const loading = ref(false)
const conflict = ref(false)
const errors = ref<Record<string, string>>({})
const sectionError = ref<Partial<Record<SettingsSection, string>>>({})
const saving = ref<SettingsSection | null>(null)
const resetting = ref<string | null>(null)
let controller: AbortController | null = null

async function load() {
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  loading.value = true
  loadError.value = null
  try {
    const res = await settingsApi.get(ctrl.signal)
    data.value = res
    form.value = formFromSettings(res.settings)
    errors.value = {}
    sectionError.value = {}
    conflict.value = false
  }
  catch (err) {
    if (!isAbortError(err))
      loadError.value = err
  }
  finally {
    if (controller === ctrl)
      loading.value = false
  }
}
onMounted(load)
onBeforeUnmount(() => controller?.abort())

const busy = computed(() => saving.value !== null || resetting.value !== null)

function src(key: string) {
  return sourceOf(data.value?.sources, key)
}

const dirty = computed<Record<SettingsSection, boolean>>(() => {
  const d = data.value
  const f = form.value
  const out = { site: false, auth: false, billing: false, gateway: false, notifications: false }
  if (!d)
    return out
  for (const s of SECTIONS)
    out[s] = isSectionDirty(s, f[s], d.settings)
  return out
})
/** 「会话亲和」 is saved on its own (AffinityCard). */
const affinityDirty = ref(false)
const anyDirty = computed(() => SECTIONS.some(s => dirty.value[s]) || affinityDirty.value)
async function onAffinitySaved(res: SettingsResponse) {
  await adopt(res)
}

function setSection<S extends SettingsSection>(f: SettingsForm, s: S, v: SettingsForm[S]) {
  f[s] = v
}

function clearSectionErrors(section: SettingsSection) {
  errors.value = Object.fromEntries(Object.entries(errors.value).filter(([k]) => !k.startsWith(`${section}.`)))
  sectionError.value = { ...sectionError.value, [section]: undefined }
}

/** Takes a PATCH response (falls back to a fresh GET when it is not the full document). */
async function adopt(res: SettingsResponse | null | undefined): Promise<SettingsResponse> {
  const full = res && res.settings && typeof res.version === 'number' ? res : await settingsApi.get()
  data.value = full
  // Banner, site name, docs link and landing switch come from /api/system/info.
  void system.load()
  return full
}

function handleError(section: SettingsSection, err: unknown) {
  if (isVersionConflict(err)) {
    conflict.value = true
    sectionError.value = { ...sectionError.value, [section]: '设置已被其他人修改，请重新加载后再保存' }
  }
  else if (isApiError(err) && err.status === 422) {
    errors.value = { ...errors.value, ...normalizeErrorKeys(fieldErrors(err)) }
    sectionError.value = { ...sectionError.value, [section]: err.message }
  }
  else {
    sectionError.value = { ...sectionError.value, [section]: errorMessage(err) }
  }
}

async function save(section: SettingsSection) {
  const d = data.value
  const f = form.value
  if (!d)
    return
  clearSectionErrors(section)
  const errs = validateSection(section, f[section])
  if (Object.keys(errs).length) {
    errors.value = { ...errors.value, ...errs }
    sectionError.value = { ...sectionError.value, [section]: '请修正标记的字段后再保存' }
    return
  }
  saving.value = section
  try {
    const res = await settingsApi.update(buildSectionPatch(section, f[section], d.settings, d.version))
    const full = await adopt(res)
    setSection(f, section, sectionFromSettings(full.settings, section))
    toast.success(`「${SECTION_TITLES[section]}」设置已保存`, { description: '所有实例将在 5 秒内生效。' })
  }
  catch (err) {
    handleError(section, err)
  }
  finally {
    saving.value = null
  }
}

async function resetField(key: string) {
  const d = data.value
  const f = form.value
  if (!d)
    return
  const [section, field] = formFieldOfKey(key)
  resetting.value = key
  try {
    const full = await adopt(await settingsApi.update(buildResetPatch(key, d.version)))
    const fresh = sectionFromSettings(full.settings, section) as Record<string, unknown>
    Object.assign(f[section], { [field]: fresh[field] })
    if (key === 'notifications.smtp.password')
      f.notifications.password = ''
    const { [key]: _drop, ...rest } = errors.value
    errors.value = rest
    toast.success(`「${FIELD_LABELS[key] ?? key}」已恢复为${src(key) === 'env' ? '环境变量中的值' : '默认值'}`)
  }
  catch (err) {
    handleError(section, err)
  }
  finally {
    resetting.value = null
  }
}

function discard(section: SettingsSection) {
  if (!data.value)
    return
  setSection(form.value, section, sectionFromSettings(data.value.settings, section))
  clearSectionErrors(section)
}

// ---------- unsaved changes guard ----------
const leaveOpen = ref(false)
let leaveResolve: ((ok: boolean) => void) | null = null
onBeforeRouteLeave(() => {
  if (!anyDirty.value)
    return true
  leaveOpen.value = true
  return new Promise<boolean>((resolve) => {
    leaveResolve = resolve
  })
})
function confirmLeave() {
  const r = leaveResolve
  leaveResolve = null
  leaveOpen.value = false
  r?.(true)
}
watch(leaveOpen, (v) => {
  if (!v && leaveResolve) {
    leaveResolve(false)
    leaveResolve = null
  }
})
useEventListener(window, 'beforeunload', (e: BeforeUnloadEvent) => {
  if (anyDirty.value) {
    e.preventDefault()
    e.returnValue = ''
  }
})

// ---------- display ----------
const readonly = computed(() => readonlyEntries(data.value?.readonly))
const dirtySections = computed(() => [...SECTIONS.filter(s => dirty.value[s]).map(s => SECTION_TITLES[s]), ...(affinityDirty.value ? ['会话亲和'] : [])])
const creditPreview = computed(() => {
  const v = form.value.billing.signupCredit.trim()
  return isValidAmount(v) ? money(v) : null
})
const minRechargePreview = computed(() => {
  const v = form.value.billing.referralMinRecharge.trim()
  return isValidAmount(v) ? money(v) : null
})
const enforceTurningOn = computed(() => form.value.billing.enforce && data.value?.settings.billing.enforce === false)
// ---------- 邮件（SMTP） ----------
/** Older backends do not send `settings.notifications`: the card explains and stays read-only. */
const smtpSupported = computed(() => !!data.value?.settings.notifications)
const savedSmtp = computed(() => data.value?.settings.notifications?.smtp ?? null)
const isProduction = computed(() => data.value?.readonly?.env === 'production')
function setSecurity(v: unknown) {
  if (v !== 'starttls' && v !== 'tls' && v !== 'none')
    return
  const n = form.value.notifications
  // Follow the conventional port when it still holds the previous mode's default.
  if (Number(n.port) === SMTP_DEFAULT_PORTS[n.security])
    n.port = SMTP_DEFAULT_PORTS[v]
  n.security = v
}
function cancelPassword() {
  form.value.notifications.passwordAction = 'keep'
  form.value.notifications.password = ''
}
const smtpTestOpen = ref(false)

// ---------- sections ----------
type Tab = SettingsSection | 'affinity' | 'lottery' | 'readonly'
const route = useRoute()
const router = useRouter()
function mark(s: SettingsSection) {
  return sectionError.value[s] ? 'error' as const : dirty.value[s] ? 'dirty' as const : null
}
const tabs = computed<SectionTab<Tab>[]>(() => [
  { value: 'site', label: '站点', icon: Globe, mark: mark('site') },
  { value: 'auth', label: '登录与注册', icon: UserPlus, mark: mark('auth') },
  { value: 'billing', label: '计费与返利', icon: Wallet, mark: mark('billing') },
  { value: 'gateway', label: '网关', icon: Network, mark: mark('gateway') },
  { value: 'affinity', label: '会话亲和', icon: Waypoints, mark: affinityDirty.value ? 'dirty' : null },
  ...(auth.can('billing.manage') ? [{ value: 'lottery' as const, label: '抽奖', icon: Dices }] : []),
  { value: 'notifications', label: '邮件与通知', icon: Mail, mark: mark('notifications') },
  { value: 'readonly', label: '环境变量', icon: Lock },
])
const tab = computed<Tab>({
  get: () => tabs.value.find(t => t.value === route.query.section)?.value ?? 'site',
  set: v => void router.replace({ query: { ...route.query, section: v } }),
})
/** Shared props of a section's card. */
function card(s: SettingsSection) {
  return { section: s, dirty: dirty.value[s], saving: saving.value === s, busy: busy.value, conflict: conflict.value, error: sectionError.value[s] }
}
/** Shared props of a setting row. */
function field(key: string) {
  return { source: src(key), error: errors.value[key], resetting: resetting.value === key, busy: busy.value, onReset: () => resetField(key) }
}

const restrictedWithoutDomains = computed(() => form.value.auth.registrationMode === 'restricted' && form.value.auth.allowedEmailDomains.length === 0)
const registrationOptions = REGISTRATION_MODES.map(m => ({ value: m, title: REGISTRATION_LABELS[m], description: REGISTRATION_DESCRIPTIONS[m] }))
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="系统设置" description="每个分组单独保存，保存后所有实例在 5 秒内生效。">
      <template #actions>
        <Button variant="outline" size="sm" :disabled="loading || busy" @click="load">
          <RefreshCw :class="loading ? 'animate-spin' : ''" />
          重新加载
        </Button>
      </template>
    </PageHeader>

    <Alert v-if="conflict" variant="destructive" data-testid="settings-conflict">
      <CircleAlert />
      <AlertTitle>设置已被其他人修改</AlertTitle>
      <AlertDescription>重新加载会获取最新设置，并丢弃本页所有未保存的修改。</AlertDescription>
      <AlertAction>
        <Button variant="outline" size="sm" :disabled="loading" @click="load">
          重新加载
        </Button>
      </AlertAction>
    </Alert>

    <ErrorState v-if="loadError && !data" :error="loadError" @retry="load" />
    <div v-else-if="!data" class="space-y-6">
      <Skeleton v-for="i in 3" :key="i" class="h-48 w-full rounded-xl" />
    </div>

    <SectionTabs v-else v-model="tab" :sections="tabs" label="设置分组">
      <template #site>
        <SettingsCard v-bind="card('site')" title="站点" description="名称、公告与对外公开的页面。" @save="save('site')" @discard="discard('site')">
          <SettingField v-bind="field('site.name')" label="站点名称" for="set-site-name" :hint="`显示在顶栏、侧边栏、浏览器标题和首页，最多 ${LIMITS.nameMax} 个字符。`">
            <Input id="set-site-name" v-model="form.site.name" :maxlength="LIMITS.nameMax" :placeholder="DEFAULT_SITE_NAME" :aria-invalid="!!errors['site.name']" />
          </SettingField>
          <SettingField v-bind="field('site.docsUrl')" label="文档链接" for="set-site-docs">
            <Input id="set-site-docs" v-model="form.site.docsUrl" type="url" placeholder="https://docs.example.com" class="font-mono text-xs" :aria-invalid="!!errors['site.docsUrl']" />
            <template #hint>
              顶栏与首页的「文档」链接。留空时使用构建变量 VITE_DOCS_URL<template v-if="DOCS_URL">
                （<span class="font-mono">{{ DOCS_URL }}</span>）
              </template><template v-else>
                （未设置，不显示文档链接）
              </template>。
            </template>
          </SettingField>
          <SettingField v-bind="field('site.landingEnabled')" layout="switch" label="公开首页" for="set-site-landing">
            <Switch id="set-site-landing" v-model="form.site.landingEnabled" />
            <template #hint>
              <template v-if="form.site.landingEnabled">
                访问 <span class="font-mono">/</span> 显示产品首页，未登录也可查看。
              </template>
              <template v-else>
                访问 <span class="font-mono">/</span> 直接进入控制台，未登录时跳转到登录页。
              </template>
            </template>
          </SettingField>
          <SettingField v-bind="field('site.publicModelPlaza')" layout="switch" label="公开模型广场" for="set-site-plaza">
            <Switch id="set-site-plaza" v-model="form.site.publicModelPlaza" data-testid="set-site-plaza" />
            <template #hint>
              <template v-if="form.site.publicModelPlaza">
                未登录访客可以在 <span class="font-mono">/models</span> 查看平台模型与价格。
              </template>
              <template v-else>
                <span class="font-mono">/models</span> 需要登录后查看，控制台中的模型广场不受影响。
              </template>
            </template>
          </SettingField>
          <SettingField v-bind="field('site.announcement')" layout="stacked" label="控制台公告" for="set-site-ann" hint="纯文本，显示在所有用户的控制台顶部。用户可以关闭，内容变化后会再次显示。留空则不显示。">
            <div class="grid gap-4 @2xl/settings:grid-cols-2">
              <div class="space-y-1.5">
                <Textarea id="set-site-ann" v-model="form.site.announcement" rows="5" :maxlength="LIMITS.announcementMax" placeholder="例如：本周六 02:00–04:00 例行维护，期间请求可能失败。" :aria-invalid="!!errors['site.announcement']" />
                <p class="text-muted-foreground text-right text-xs tabular-nums">
                  {{ form.site.announcement.trim().length }} / {{ LIMITS.announcementMax }}
                </p>
              </div>
              <div class="bg-background self-start overflow-hidden rounded-lg border" data-testid="announcement-preview">
                <div class="bg-muted/60 flex h-8 items-center gap-2 border-b px-3">
                  <span class="bg-primary size-3 rounded-sm" />
                  <span class="truncate text-xs font-semibold">{{ form.site.name.trim() || DEFAULT_SITE_NAME }}</span>
                  <span class="text-muted-foreground ml-auto text-xs">预览</span>
                </div>
                <AnnouncementBanner v-if="form.site.announcement.trim()" :text="form.site.announcement" preview />
                <p v-else class="text-muted-foreground px-3 py-2 text-xs">
                  公告为空，不显示横幅。
                </p>
                <div class="space-y-1.5 p-3" aria-hidden="true">
                  <div class="bg-muted h-2 w-1/3 rounded" />
                  <div class="bg-muted h-2 w-2/3 rounded" />
                </div>
              </div>
            </div>
          </SettingField>
        </SettingsCard>
      </template>

      <template #auth>
        <SettingsCard v-bind="card('auth')" title="登录与注册" description="新用户首次登录时是否自动创建账号。登录方式由环境变量配置。" @save="save('auth')" @discard="discard('auth')">
          <SettingField v-bind="field('auth.registrationMode')" layout="stacked" label="注册模式">
            <ChoiceCards v-model="form.auth.registrationMode" class="@2xl/settings:grid-cols-3" label="注册模式" :options="registrationOptions" />
          </SettingField>
          <SettingField v-if="form.auth.registrationMode === 'restricted'" v-bind="field('auth.allowedEmailDomains')" layout="stacked" label="允许的邮箱域名" for="set-auth-domains">
            <DomainTagsInput id="set-auth-domains" v-model="form.auth.allowedEmailDomains" :invalid="!!errors['auth.allowedEmailDomains']" />
            <template #hint>
              <span v-if="restrictedWithoutDomains" class="text-warning">列表为空时，只有 OMNIGATE_AUTH_ALLOWED_IDENTITIES 中列出的用户可以自动注册。</span>
              <template v-else>
                域名完全相同才会自动创建账号，不含子域名，不区分大小写。可粘贴多个。
              </template>
            </template>
          </SettingField>
        </SettingsCard>
      </template>

      <template #billing>
        <SettingsCard v-bind="card('billing')" title="计费与返利" description="余额强制、新用户赠送余额与邀请返利。" @save="save('billing')" @discard="discard('billing')">
          <SettingField v-bind="field('billing.enforce')" layout="switch" label="余额强制" for="set-bill-enforce">
            <Switch id="set-bill-enforce" v-model="form.billing.enforce" />
            <template #hint>
              <template v-if="form.billing.enforce">
                预付费模式：可用余额大于 0 才放行，并按「输入估算 + max_tokens（如请求指定）」预留金额，结束后按实际用量结算。余额不足时返回 402。没有售价的模型不受限制。
              </template>
              <template v-else>
                只记录费用，不拦截请求，适合个人自用。
              </template>
              <span v-if="enforceTurningOn" class="mt-1 block text-warning">保存后立即生效，请确认用户已有足够余额。</span>
              <span class="mt-1 block">与「兑换码」页面中的「余额强制」是同一个设置。</span>
            </template>
          </SettingField>
          <SettingField v-bind="field('billing.reservationCap')" label="对话单次预留上限" for="set-bill-cap" hint="只限制钱包按量对话的临时预留，0 表示不设上限。固定请求费仍会预留。上限过低时，并发请求可能导致余额为负。">
            <UnitInput id="set-bill-cap" v-model="form.billing.reservationCap" inputmode="decimal" placeholder="0" :prefix="currency?.symbol" :suffix="currency?.code" :aria-invalid="!!errors['billing.reservationCap']" />
          </SettingField>
          <SettingField v-bind="field('billing.signupCredit')" label="新用户赠送余额" for="set-bill-credit">
            <UnitInput id="set-bill-credit" v-model="form.billing.signupCredit" inputmode="decimal" placeholder="0" :prefix="currency?.symbol" :suffix="currency?.code" :aria-invalid="!!errors['billing.signupCredit']" />
            <template #hint>
              账号创建时赠送到钱包，0 表示不赠送。<template v-if="creditPreview">
                当前：{{ creditPreview }}
              </template>
            </template>
          </SettingField>
          <SettingField v-bind="field('billing.referralEnabled')" layout="switch" label="邀请返利" for="set-bill-referral" hint="受邀用户每次用余额兑换码充值时，按比例返到邀请人钱包。套餐兑换码、余额购买、管理员调整与注册赠送都不返利。关闭时仍会记录邀请关系。">
            <Switch id="set-bill-referral" v-model="form.billing.referralEnabled" />
          </SettingField>
          <SettingField v-bind="field('billing.referralRate')" label="返利比例" for="set-bill-referral-rate" hint="返利 = 单次充值金额 × 比例。0–100，最多 2 位小数。">
            <UnitInput id="set-bill-referral-rate" v-model="form.billing.referralRate" inputmode="decimal" placeholder="10" suffix="%" :aria-invalid="!!errors['billing.referralRate']" />
          </SettingField>
          <SettingField v-bind="field('billing.referralMinRecharge')" label="起返金额" for="set-bill-referral-min">
            <UnitInput id="set-bill-referral-min" v-model="form.billing.referralMinRecharge" inputmode="decimal" placeholder="0" :prefix="currency?.symbol" :suffix="currency?.code" :aria-invalid="!!errors['billing.referralMinRecharge']" />
            <template #hint>
              单次充值不低于该值才返利，0 表示不限。<template v-if="minRechargePreview">
                当前：{{ minRechargePreview }}
              </template>
            </template>
          </SettingField>
        </SettingsCard>
      </template>

      <template #gateway>
        <SettingsCard v-bind="card('gateway')" title="网关" description="没有路由规则命中时的默认重试，以及请求日志保留。" @save="save('gateway')" @discard="discard('gateway')">
          <SettingField v-bind="field('gateway.maxAttempts')" label="默认最多尝试次数" for="set-gw-attempts" hint="一次请求最多尝试的渠道数，含首次，1–5。">
            <UnitInput id="set-gw-attempts" v-model="form.gateway.maxAttempts" type="number" min="1" max="5" step="1" suffix="次" :aria-invalid="!!errors['gateway.maxAttempts']" />
          </SettingField>
          <SettingField v-bind="field('gateway.logRetentionDays')" label="请求日志保留" for="set-gw-retention" hint="超过保留期的日志会定期清理，清理时按天汇总用量，累计统计和年度报告不受影响。0 表示永久保留。">
            <UnitInput id="set-gw-retention" v-model="form.gateway.logRetentionDays" type="number" min="0" :max="LIMITS.logRetentionDays[1]" step="1" suffix="天" :aria-invalid="!!errors['gateway.logRetentionDays']" />
          </SettingField>
          <SettingField v-bind="field('gateway.retryOn')" layout="stacked" label="默认重试条件" hint="勾选的失败类型会换下一个渠道重试，未勾选的直接返回给客户端。命中路由规则的请求使用规则自己的重试条件。">
            <RetryOnPicker v-model="form.gateway.retryOn" id-prefix="set-gw-retry" class="@3xl/settings:grid-cols-3" />
          </SettingField>
          <SettingField v-bind="field('gateway.disconnectDrainSeconds')" label="断开后补读用量" for="set-gw-drain" hint="客户端中途断开流式请求后，继续读取上游的最长时间，用来取得最终用量并按实际用量计费。上游会继续生成，因此请求费用可能增加。0 表示立即停止。">
            <UnitInput id="set-gw-drain" v-model="form.gateway.disconnectDrainSeconds" type="number" min="0" :max="LIMITS.disconnectDrainSeconds[1]" step="1" suffix="秒" :aria-invalid="!!errors['gateway.disconnectDrainSeconds']" />
          </SettingField>
          <SettingField v-bind="field('gateway.pluginRoutesEnabled')" layout="switch" label="插件路由" for="set-gw-plugin-routes" hint="开放已批准插件在主域名上注册的直通地址，只对平台渠道生效。关闭后这些地址停用，进行中的任务也无法查询。">
            <Switch id="set-gw-plugin-routes" v-model="form.gateway.pluginRoutesEnabled" />
          </SettingField>
        </SettingsCard>
        <GatewayRoutesCard :enabled="data?.settings.gateway.pluginRoutesEnabled" />
      </template>

      <template #affinity>
        <AffinityCard v-if="data" :data="data" :busy="busy" :conflict="conflict" @saved="onAffinitySaved" @conflict="conflict = true" @dirty="(v: boolean) => (affinityDirty = v)" />
      </template>

      <template v-if="auth.can('billing.manage')" #lottery>
        <LotterySettings />
      </template>

      <template #notifications>
        <SettingGroup v-if="!smtpSupported" title="邮件与通知" data-section="notifications">
          <p class="text-muted-foreground px-6 py-5 text-sm" data-testid="smtp-unsupported">
            当前服务端版本未返回邮件设置（notifications.*），升级服务端后可在此配置 SMTP。
          </p>
        </SettingGroup>
        <template v-else>
          <SettingsCard v-bind="card('notifications')" title="邮件与通知" description="发送通知邮件与邮箱验证码的 SMTP 服务。服务器留空时邮件不可用，站内通知照常记录。" @save="save('notifications')" @discard="discard('notifications')">
            <template #actions>
              <Button type="button" variant="outline" size="sm" :disabled="!savedSmtp?.host" :title="savedSmtp?.host ? undefined : '保存 SMTP 服务器后才能发送测试邮件'" data-testid="smtp-test" @click="smtpTestOpen = true">
                <Send />
                发送测试邮件
              </Button>
            </template>
            <SettingField v-bind="field('notifications.enabled')" layout="switch" label="通知总开关" for="set-ntf-enabled" :hint="form.notifications.enabled ? '按用户的通知设置发送站内通知、邮件与 Webhook。' : '已暂停所有通知的产生与发送，包括站内、邮件和 Webhook。'">
              <Switch id="set-ntf-enabled" v-model="form.notifications.enabled" data-testid="ntf-enabled" />
            </SettingField>
            <SettingField v-bind="field('notifications.smtp.host')" label="SMTP 服务器" for="set-smtp-host">
              <Input id="set-smtp-host" v-model="form.notifications.host" placeholder="smtp.example.com" class="font-mono text-xs" autocomplete="off" :aria-invalid="!!errors['notifications.smtp.host']" data-testid="smtp-host" />
            </SettingField>
            <SettingField v-bind="field('notifications.smtp.security')" label="加密方式" for="set-smtp-security">
              <Select :model-value="form.notifications.security" @update:model-value="setSecurity">
                <SelectTrigger id="set-smtp-security" class="w-full" data-testid="smtp-security">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="m in SMTP_SECURITY" :key="m" :value="m">
                    {{ SMTP_SECURITY_LABELS[m] }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <template #hint>
                <span :class="form.notifications.security === 'none' ? 'text-warning' : ''">
                  {{ SMTP_SECURITY_HINTS[form.notifications.security] }}<template v-if="form.notifications.security === 'none' && isProduction">
                    当前为生产环境，保存会被拒绝。
                  </template>
                </span>
              </template>
            </SettingField>
            <SettingField v-bind="field('notifications.smtp.port')" label="端口" for="set-smtp-port">
              <Input id="set-smtp-port" v-model="form.notifications.port" type="number" min="1" max="65535" step="1" class="tabular-nums" :aria-invalid="!!errors['notifications.smtp.port']" data-testid="smtp-port" />
            </SettingField>
            <SettingField v-bind="field('notifications.smtp.username')" label="用户名" for="set-smtp-user" hint="留空表示不进行 SMTP 认证。">
              <Input id="set-smtp-user" v-model="form.notifications.username" autocomplete="off" class="font-mono text-xs" data-testid="smtp-username" />
            </SettingField>
            <SettingField v-bind="field('notifications.smtp.password')" label="密码" for="set-smtp-pass" hint="加密存储，只显示是否已设置。">
              <div v-if="form.notifications.passwordAction === 'keep'" class="flex h-9 items-center gap-2 rounded-md border px-3" data-testid="smtp-password-state">
                <KeyRound class="text-muted-foreground size-4 shrink-0" />
                <span class="flex-1 truncate text-sm" :class="savedSmtp?.passwordSet ? '' : 'text-muted-foreground'">{{ savedSmtp?.passwordSet ? '已设置' : '未设置' }}</span>
                <Button type="button" variant="outline" size="xs" data-testid="smtp-password-replace" @click="form.notifications.passwordAction = 'replace'">
                  {{ savedSmtp?.passwordSet ? '更换' : '设置' }}
                </Button>
                <Button v-if="savedSmtp?.passwordSet" type="button" variant="ghost" size="xs" class="text-destructive" data-testid="smtp-password-clear" @click="form.notifications.passwordAction = 'clear'">
                  清除
                </Button>
              </div>
              <div v-else-if="form.notifications.passwordAction === 'clear'" class="flex h-9 items-center gap-2 rounded-md border border-dashed px-3">
                <span class="text-destructive flex-1 truncate text-sm">保存后清除密码</span>
                <Button type="button" variant="ghost" size="xs" @click="cancelPassword">
                  撤销
                </Button>
              </div>
              <div v-else class="flex gap-2">
                <Input id="set-smtp-pass" v-model="form.notifications.password" type="password" autocomplete="new-password" placeholder="新密码" class="font-mono text-xs" :aria-invalid="!!errors['notifications.smtp.password']" data-testid="smtp-password" />
                <Button type="button" variant="ghost" @click="cancelPassword">
                  取消
                </Button>
              </div>
            </SettingField>
            <SettingField v-bind="field('notifications.smtp.from')" label="发件人" for="set-smtp-from" hint="需与 SMTP 账号允许的发件地址一致。">
              <Input id="set-smtp-from" v-model="form.notifications.from" :placeholder="`${form.site.name.trim() || DEFAULT_SITE_NAME} <noreply@example.com>`" class="font-mono text-xs" :aria-invalid="!!errors['notifications.smtp.from']" data-testid="smtp-from" />
            </SettingField>
            <SettingField v-bind="field('notifications.emailRateLimitPerHour')" label="每用户邮件上限" for="set-ntf-rate" hint="超出的邮件合并为一封摘要，默认 20。">
              <UnitInput id="set-ntf-rate" v-model="form.notifications.emailRateLimitPerHour" type="number" min="1" :max="LIMITS.emailRateLimitPerHour[1]" step="1" suffix="封 / 小时" :aria-invalid="!!errors['notifications.emailRateLimitPerHour']" data-testid="smtp-rate" />
            </SettingField>
          </SettingsCard>
        </template>
      </template>

      <template #readonly>
        <SettingGroup title="由环境变量控制" description="与安全边界相关的配置只能通过环境变量设置，修改后需要重启服务。" data-section="readonly">
          <dl v-if="readonly.length" class="divide-y">
            <div v-for="e in readonly" :key="e.key" class="grid gap-1 px-6 py-4 text-sm @xl/settings:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] @xl/settings:gap-6">
              <dt class="space-y-0.5">
                <span class="font-medium">{{ e.label }}</span>
                <p v-if="e.env" class="text-muted-foreground font-mono text-[11px] break-all">
                  {{ e.env }}
                </p>
              </dt>
              <dd class="min-w-0 self-center font-mono text-xs break-all">
                {{ e.value }}
              </dd>
            </div>
          </dl>
          <p v-else class="text-muted-foreground px-6 py-5 text-sm">
            服务端未返回只读配置。
          </p>
        </SettingGroup>
      </template>
    </SectionTabs>

    <SmtpTestDialog v-model:open="smtpTestOpen" :default-to="auth.user?.email ?? null" :dirty="dirty.notifications" />

    <ConfirmDialog
      v-model:open="leaveOpen"
      title="放弃未保存的修改？"
      confirm-text="离开"
      cancel-text="留在本页"
      destructive
      @confirm="confirmLeave"
    >
      <p>以下分组有尚未保存的修改：{{ dirtySections.join('、') }}。离开后这些修改将丢失。</p>
    </ConfirmDialog>
  </div>
</template>
