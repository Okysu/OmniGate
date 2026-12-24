<script setup lang="ts">
import type { ControlRule } from '@/lib/control'
import { computed, ref } from 'vue'
import { ArrowDown, ArrowUp, MoreHorizontal, Pencil, Plus, ShieldCheck, Trash2 } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'
import FormField from '@/components/FormField.vue'
import MultiSelect from '@/components/MultiSelect.vue'
import UnitInput from '@/components/UnitInput.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Field, FieldContent, FieldDescription, FieldLabel, FieldTitle } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Item, ItemActions, ItemContent, ItemDescription, ItemMedia, ItemTitle } from '@/components/ui/item'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { controlActions, controlLines } from '@/lib/control'

const props = defineProps<{ channels: { value: string, label: string }[], models: { value: string, label: string }[] }>()
const rules = defineModel<ControlRule[]>({ required: true })

const ACTION_HINTS: Record<ControlRule['action'], string> = {
  audit: '只写记录，不影响请求。',
  block: '同步等待主审，命中时返回 403。',
  notify: '放行，并通知触发请求的用户。',
  ban: '放行本次请求，随后停用账号。',
  review_ban: '窗口内多次命中后，由模型复审再决定是否停用。',
}
const ACTION_CLASSES: Record<ControlRule['action'], string> = {
  audit: 'text-muted-foreground',
  block: 'border-amber-500/40 text-amber-700 dark:text-amber-400',
  notify: 'border-action/30 bg-action/10 text-action',
  ban: 'border-destructive/40 text-destructive',
  review_ban: 'border-destructive/40 text-destructive',
}

const channelName = computed(() => new Map(props.channels.map(c => [c.value, c.label])))
function brief(names: string[], all: string) {
  return names.length === 0 ? all : names.length > 2 ? `${names.slice(0, 2).join('、')} 等 ${names.length} 个` : names.join('、')
}
function scope(rule: ControlRule) {
  const text = `${brief(rule.channelIds.map(id => channelName.value.get(id) ?? id), '全部渠道')} · ${brief(rule.models, '全部模型')}`
  return rule.action === 'review_ban' ? `${text} · ${Math.round((rule.windowSeconds ?? 0) / 60)} 分钟内命中 ${rule.windowHits} 次后复审` : text
}

// ---------- editor: works on a copy, applied with 「完成」 ----------
const draft = ref<ControlRule | null>(null)
const isNew = ref(false)
const open = computed({ get: () => draft.value !== null, set: (v) => { if (!v) draft.value = null } })
function edit(rule: ControlRule) {
  isNew.value = false
  draft.value = JSON.parse(JSON.stringify(rule)) as ControlRule
}
function add() {
  isNew.value = true
  draft.value = { id: crypto.randomUUID(), name: '新规则', enabled: false, channelIds: [], models: [], action: 'audit', notifyAdmins: false, notifyUser: false }
}
function setAction(value: unknown) {
  const rule = draft.value
  if (!rule || typeof value !== 'string')
    return
  rule.action = value as ControlRule['action']
  if (rule.action === 'review_ban') {
    rule.windowSeconds ||= 3600
    rule.windowHits ||= 3
    rule.reviewThreshold ||= 0.8
    rule.reviewModels ??= []
  }
}
function apply() {
  const rule = draft.value
  if (!rule)
    return
  rules.value = isNew.value ? [...rules.value, rule] : rules.value.map(r => r.id === rule.id ? rule : r)
  draft.value = null
}
function move(index: number, delta: number) {
  const list = [...rules.value]
  const [rule] = list.splice(index, 1)
  list.splice(index + delta, 0, rule!)
  rules.value = list
}
</script>

<template>
  <SettingGroup title="管控规则" description="从上到下采用第一条匹配的启用规则，渠道和模型需同时满足。只记录命中和检查异常，正常放行不保存内容。">
    <template #action>
      <Button type="button" size="sm" variant="outline" @click="add">
        <Plus />
        新增规则
      </Button>
    </template>
    <EmptyState v-if="!rules.length" :icon="ShieldCheck" title="还没有规则" description="添加规则后，匹配的请求才会被审查。">
      <Button type="button" size="sm" @click="add">
        <Plus />
        新增规则
      </Button>
    </EmptyState>
    <Item v-for="(rule, index) in rules" :key="rule.id" class="rounded-none px-6 py-4">
      <ItemMedia class="bg-muted text-muted-foreground size-7 rounded-full text-xs font-medium tabular-nums">
        {{ index + 1 }}
      </ItemMedia>
      <ItemContent class="min-w-0">
        <ItemTitle class="max-w-full" :class="rule.enabled ? '' : 'text-muted-foreground'">
          <span class="truncate">{{ rule.name || '未命名规则' }}</span>
          <Badge variant="outline" class="shrink-0" :class="ACTION_CLASSES[rule.action]">
            {{ controlActions[rule.action] }}
          </Badge>
        </ItemTitle>
        <ItemDescription class="line-clamp-1 text-[13px]">
          {{ scope(rule) }}
        </ItemDescription>
      </ItemContent>
      <ItemActions>
        <Switch v-model="rule.enabled" :aria-label="`启用「${rule.name}」`" />
        <Button type="button" variant="ghost" size="icon-sm" :aria-label="`编辑「${rule.name}」`" @click="edit(rule)">
          <Pencil />
        </Button>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <Button type="button" variant="ghost" size="icon-sm" :aria-label="`${rule.name} 的更多操作`">
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem :disabled="index === 0" @select="move(index, -1)">
              <ArrowUp />
              上移
            </DropdownMenuItem>
            <DropdownMenuItem :disabled="index === rules.length - 1" @select="move(index, 1)">
              <ArrowDown />
              下移
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" @select="rules = rules.filter(r => r.id !== rule.id)">
              <Trash2 />
              移除
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </ItemActions>
    </Item>
  </SettingGroup>

  <Sheet v-model:open="open">
    <SheetContent v-if="draft" class="w-full gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-2xl">
      <SheetHeader class="border-b">
        <SheetTitle>{{ isNew ? '新增规则' : '编辑规则' }}</SheetTitle>
        <SheetDescription>完成后还需点页面右上角的「保存配置」才会生效。</SheetDescription>
      </SheetHeader>
      <form id="control-rule-form" class="flex-1 space-y-6 overflow-y-auto p-6" @submit.prevent="apply">
        <div class="space-y-5">
          <FormField label="规则名称" for="rule-name">
            <Input id="rule-name" v-model="draft.name" />
          </FormField>
          <FormField label="适用渠道" hint="不选则匹配全部渠道。">
            <MultiSelect v-model="draft.channelIds" :options="channels" empty-label="全部渠道" placeholder="搜索渠道" />
          </FormField>
          <FormField label="适用模型" for="rule-models">
            <Textarea id="rule-models" :model-value="draft.models.join('\n')" rows="3" class="font-mono text-xs" placeholder="全部模型" @change="(e: Event) => draft && (draft.models = controlLines((e.target as HTMLTextAreaElement).value))" />
            <template #hint>
              每行一个模型 ID 或通配符，如 <code>gpt-*</code>；正则以 <code>re:</code> 开头，如 <code>re:^gpt-6\.[12]-(sol|astra)$</code>。
            </template>
          </FormField>
        </div>

        <div class="space-y-3">
          <p class="text-sm font-medium">
            命中后的动作
          </p>
          <RadioGroup :model-value="draft.action" class="grid gap-2 sm:grid-cols-2" aria-label="命中后的动作" @update:model-value="setAction">
            <FieldLabel v-for="(label, value) in controlActions" :key="value" :for="`rule-action-${value}`" class="cursor-pointer">
              <Field orientation="horizontal">
                <FieldContent>
                  <FieldTitle>{{ label }}</FieldTitle>
                  <FieldDescription class="text-xs">
                    {{ ACTION_HINTS[value] }}
                  </FieldDescription>
                </FieldContent>
                <RadioGroupItem :id="`rule-action-${value}`" :value="value" />
              </Field>
            </FieldLabel>
          </RadioGroup>
          <p v-if="draft.action === 'ban'" class="text-muted-foreground text-[13px] leading-relaxed">
            停用后该账号所有 Key 的后续请求都会失效，没有自动解封期限，可由管理员复核后恢复。系统管理员账号不会被自动停用。
          </p>
        </div>

        <SettingGroup v-if="draft.action === 'review_ban'" title="累计复审" description="命中的请求先放行。复审确认违规且达到置信度时才停用账号，证据不足或复审失败都不停用。需开启「保存文本摘要」。">
          <SettingRow label="统计窗口" for="rule-window" description="按用户和规则滑动统计。">
            <UnitInput id="rule-window" :model-value="(draft.windowSeconds ?? 0) / 60" type="number" min="1" max="43200" suffix="分钟" @update:model-value="v => draft && (draft.windowSeconds = Math.round(Number(v) * 60))" />
          </SettingRow>
          <SettingRow label="触发复审的命中次数" for="rule-hits" description="每新增这么多次触发一轮。人工复核为未命中的记录不计入。">
            <UnitInput id="rule-hits" v-model.number="draft.windowHits" type="number" min="1" max="50" suffix="次" />
          </SettingRow>
          <SettingRow label="复审模型" description="平台全局渠道中的文本模型，按顺序尝试。">
            <MultiSelect :model-value="draft.reviewModels ?? []" :options="models" empty-label="选择平台模型" placeholder="搜索模型" @update:model-value="v => draft && (draft.reviewModels = v)" />
          </SettingRow>
          <SettingRow label="停用置信度" for="rule-threshold" description="0—1。模型判定违规且不低于该值才停用账号。">
            <Input id="rule-threshold" v-model.number="draft.reviewThreshold" type="number" min="0.01" max="1" step="0.01" class="tabular-nums" />
          </SettingRow>
        </SettingGroup>

        <SettingGroup>
          <SettingRow layout="switch" label="启用规则" for="rule-enabled">
            <Switch id="rule-enabled" v-model="draft.enabled" />
          </SettingRow>
          <SettingRow layout="switch" label="通知管理员" for="rule-admins" description="向启用的系统管理员发送站内通知，SMTP 可用时同时发邮件。">
            <Switch id="rule-admins" v-model="draft.notifyAdmins" />
          </SettingRow>
          <SettingRow layout="switch" label="通知触发用户" for="rule-user" :description="draft.action === 'notify' ? '「通知用户」动作始终发送。' : '在动作之外再通知用户。'">
            <Switch id="rule-user" :model-value="draft.action === 'notify' || draft.notifyUser" :disabled="draft.action === 'notify'" @update:model-value="v => draft && (draft.notifyUser = v)" />
          </SettingRow>
        </SettingGroup>
      </form>
      <SheetFooter class="border-t sm:flex-row sm:justify-end">
        <Button type="button" variant="outline" @click="open = false">
          取消
        </Button>
        <Button type="submit" form="control-rule-form">
          完成
        </Button>
      </SheetFooter>
    </SheetContent>
  </Sheet>
</template>
