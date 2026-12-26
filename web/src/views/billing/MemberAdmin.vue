<script setup lang='ts'>
import type { Member, Membership, Source } from '@/lib/membership'
import { computed, onMounted, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import PageHeader from '@/components/PageHeader.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Badge } from '@/components/ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Award, ChevronRight, Eye, Receipt, RefreshCw, Tags, Trash2, Users } from '@lucide/vue'
import DataPagination from '@/components/DataPagination.vue'
import SectionTabs from '@/components/settings/SectionTabs.vue'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { date, membership, stage, memberImport, validateImport } from '@/lib/membership'
import { fetchAllPlans } from '@/lib/endpoints'
import { errorMessage } from '@/lib/api'

const config = ref<Membership>()
const sources = ref<Source[]>([])
const members = ref<Member[]>([])
const groups = ref<string[]>([])
const selected = ref<Record<string, boolean>>({})
const sections = [
  { value: 'members', label: '会员列表', icon: Users },
  { value: 'levels', label: '等级规则', icon: Award },
  { value: 'rates', label: '套餐折扣', icon: Tags },
  { value: 'sources', label: '充值来源', icon: Receipt },
]
const kinds: Record<string, string> = { wallet_credit: '余额码', plan: '套餐码', manual: '人工入账' }
const tab = ref('members')
const source = ref<Source>()
const detail = ref<Member>()
const query = ref('')
const status = ref('included')
const kind = ref('all')
const rank = ref('all')
const page = ref(1)
const size = 15
const offset = computed(() => (page.value - 1) * size)
const search = ref('')
const message = ref('')
const busy = ref(false)
const preview = ref('')
const confirm = ref(false)
const reverse = ref('')
const reason = ref('')
const active = ref(1)
const level = computed(() => config.value?.levels[active.value])
const saved = ref('')
const original = ref<Member[]>([])
const data = computed(() => memberImport(config.value!, sources.value, selected.value))
const dirty = computed(() => !!config.value && saved.value !== JSON.stringify(data.value))
const ready = computed(() => !!preview.value && preview.value === JSON.stringify(data.value))
const shown = computed(() => ready.value ? members.value : original.value)
const filtered = computed(() => shown.value.filter(m =>
  (rank.value === 'all' || String(m.state.level) === rank.value)
  && (m.name + m.id).toLowerCase().includes(search.value.trim().toLowerCase()))
  .sort((a, b) => b.state.level - a.state.level || Number(b.state.growth) - Number(a.state.growth)))
const filteredSources = computed(() => sources.value.filter(s =>
  (kind.value === 'all' || s.kind === kind.value)
  && (status.value === 'all' || (status.value === 'selected' ? selected.value[s.id] : s.included === (status.value === 'included')))
  && (s.label + s.id + s.amount).toLowerCase().includes(query.value.trim().toLowerCase())))
watch([tab, query, search, rank, kind, status, ready], () => { page.value = 1 })
watch(() => filteredSources.value.length, count => {
  if (tab.value === 'sources')
    page.value = Math.max(1, Math.min(page.value, Math.ceil(count / size)))
})

async function load() {
  const [a, p] = await Promise.all([membership.admin(), fetchAllPlans()])
  for (const item of a.config.levels)
    item.rates ??= []
  config.value = a.config
  sources.value = a.sources ?? []
  original.value = a.members ?? []
  selected.value = {}
  status.value = a.sources?.some(s => s.included) ? 'included' : 'pending'
  page.value = 1
  preview.value = ''
  saved.value = JSON.stringify(data.value)
  groups.value = [...new Set(p.filter(x => !x.hidden).map(x => x.group).filter((g): g is string => !!g))]
}

async function run(kind: string) {
  if (busy.value)
    return
  busy.value = true
  message.value = ''
  try {
    if (kind === 'preview') {
      preview.value = ''
      message.value = validateImport(data.value)
      if (message.value)
        return
      const payload = JSON.stringify(data.value)
      members.value = (await membership.preview(JSON.parse(payload))).members ?? []
      preview.value = payload
      rank.value = 'all'
      tab.value = 'members'
      search.value = ''
    }
    else {
      if (kind === 'save') {
        if (!ready.value)
          return
        await membership.save(data.value)
        confirm.value = false
        message.value = '成长体系已保存。'
      }
      if (kind === 'reverse') {
        if (dirty.value)
          return
        await membership.reverse(reverse.value, reason.value)
        reverse.value = ''
        reason.value = ''
        message.value = '成长流水已冲正，钱包余额未调整。'
      }
      await load()
    }
  }
  catch (e) {
    message.value = errorMessage(e)
  }
  finally {
    busy.value = false
  }
}

function addGroup(g: unknown) {
  if (typeof g !== 'string' || !level.value || level.value.rates.some(r => r.group === g))
    return
  level.value.rates.push({ group: g, new: 100, renew: 100, upgrade: 100 })
}
onMounted(() => run('load'))
</script>
<template>
  <div class="min-w-0 space-y-6">
    <PageHeader title="成长体系" description="管理星轨计划的会员等级、充值认定和折扣。">
      <template #badge>
        <Badge v-if="config" variant="secondary">
          {{ config.enabled ? '已启用' : '已关闭' }}{{ dirty ? ' · 草稿' : '' }}
        </Badge>
      </template>
      <template #actions>
        <Button size="sm" variant="outline" :disabled="busy" @click="run('load')">
          <RefreshCw :class="{ 'animate-spin': busy }" />{{ dirty || preview ? '放弃编辑' : '刷新' }}
        </Button>
        <Button size="sm" variant="outline" :disabled="busy || !config" @click="run('preview')">
          <Eye />预览等级
        </Button>
        <Button size="sm" :disabled="busy || !ready || !dirty" @click="message = ''; confirm = true">
          保存配置
        </Button>
      </template>
    </PageHeader>
    <p v-if="message" role="status" class="text-sm">
      {{ message }}
    </p>
    <p v-if="busy && !config" class="text-muted-foreground text-sm">
      正在读取会员配置…
    </p>
    <template v-if="config">
      <div v-if="dirty || preview" class="bg-muted flex flex-wrap items-center justify-between gap-2 rounded-lg px-4 py-3 text-sm" role="status">
        {{ ready ? '正在预览，尚未写入线上配置。' : '配置已更改，保存前请重新预览等级。' }}
        <Button v-if="ready" variant="outline" size="sm" @click="preview = ''">
          退出预览
        </Button>
      </div>
      <SectionTabs v-model="tab" :sections="sections" label="成长体系设置" :inert="busy">
        <template #members>
          <SettingGroup :title="ready ? '会员预览' : '会员列表'" :description="'共 ' + shown.length + ' 个账号，' + shown.filter(m => m.state.level > 0).length + ' 人已获得会员等级。'">
            <div class="flex flex-wrap gap-2 px-4 py-3">
              <Input v-model="search" class="min-w-36 flex-1" placeholder="搜索会员名称或用户 ID" aria-label="搜索会员" />
              <Select v-model="rank">
                <SelectTrigger class="w-40" aria-label="筛选会员等级">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">
                    全部等级
                  </SelectItem>
                  <SelectItem v-for="(l, i) in config.levels" :key="i" :value="String(i)">
                    Lv.{{ i }} {{ l.name }} ({{ shown.filter(m => m.state.level === i).length }})
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Table class="tabular-nums">
              <TableHeader>
                <TableRow>
                  <TableHead>会员</TableHead><TableHead>当前等级</TableHead>
                  <TableHead class="text-right">
                    累计成长
                  </TableHead><TableHead class="text-right">
                    本月充值
                  </TableHead>
                  <TableHead class="text-right">
                    保级余额
                  </TableHead><TableHead>考核月份</TableHead><TableHead class="text-right">
                    操作
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="m in filtered.slice(offset, offset + size)" :key="m.id">
                  <TableCell><span class="block max-w-48 truncate font-medium" :title="m.name">{{ m.name }}</span></TableCell>
                  <TableCell>
                    <Badge variant="secondary">
                      Lv.{{ m.state.level }}
                    </Badge> {{ config.levels[m.state.level]?.name }}
                  </TableCell>
                  <TableCell class="text-right">
                    {{ m.state.growth }}
                  </TableCell>
                  <TableCell class="text-right">
                    ¥{{ m.state.monthPaid }}
                  </TableCell>
                  <TableCell class="text-right">
                    ¥{{ m.state.balance }}
                  </TableCell>
                  <TableCell>{{ m.state.assessment || '免考核' }}</TableCell>
                  <TableCell class="text-right">
                    <Button size="sm" variant="ghost" @click="detail = m">
                      详情<ChevronRight />
                    </Button>
                  </TableCell>
                </TableRow>
                <TableRow v-if="!filtered.length">
                  <TableCell colspan="7" class="text-muted-foreground py-10 text-center">
                    没有匹配的会员
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <DataPagination v-model:page="page" class="px-4 py-3" :page-size="size" :total="filtered.length" />
          </SettingGroup>
        </template>
        <template #levels>
          <SettingGroup title="等级规则">
            <SettingRow label="启用星轨计划" for="member-enable" description="关闭后暂停会员权益，已累计的成长值保留。" layout="switch">
              <Switch id="member-enable" v-model="config.enabled" />
            </SettingRow>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>等级</TableHead><TableHead>名称</TableHead><TableHead>成长门槛</TableHead><TableHead>月保级 (¥)</TableHead><TableHead>按量实付 (%)</TableHead><TableHead>赠抽次数</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="(l, i) in config.levels" :key="i">
                  <TableCell class="font-medium">
                    Lv.{{ i }}
                  </TableCell>
                  <TableCell><Input v-model="l.name" class="min-w-32" aria-label="等级名称" /></TableCell>
                  <TableCell><span v-if="!i || stage(config.started)">{{ l.threshold }}</span><Input v-else v-model.number="l.threshold" type="number" min="0" aria-label="成长门槛" /></TableCell>
                  <TableCell><span v-if="!i || stage(config.started)">{{ l.keep || '免保级' }}</span><Input v-else v-model.number="l.keep" type="number" min="0" aria-label="每月保级" /></TableCell>
                  <TableCell><Input v-model.number="l.wallet" type="number" min="1" max="100" :disabled="!i" aria-label="钱包实付百分比" /></TableCell>
                  <TableCell><Input v-model.number="l.draws" type="number" :disabled="!l.keep && !l.draws" min="0" max="100" aria-label="达标赠抽" /></TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <p class="text-muted-foreground px-6 py-4 text-sm">
              首次启用后锁定成长门槛和保级金额。每月充值达标后可领取赠抽，填 0 关闭。
            </p>
          </SettingGroup>
        </template>
        <template #rates>
          <SettingGroup v-if="level" title="套餐折扣" description="按分组填写实付百分比，95 表示原价的 95%。活动价更低时优先使用活动价。">
            <div class="flex flex-wrap justify-between gap-2 px-4 py-3">
              <Select :model-value="String(active)" @update:model-value="active = Number($event)">
                <SelectTrigger aria-label="选择会员等级">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="(l, i) in config.levels.slice(1)" :key="i" :value="String(i + 1)">
                    Lv.{{ i + 1 }} {{ l.name }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <Select :key="active + '-' + level.rates.length" @update:model-value="addGroup">
                <SelectTrigger><SelectValue placeholder="添加套餐分组" /></SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="g in groups" :key="g" :value="g" :disabled="level.rates.some(r => r.group === g)">
                    {{ g }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Table>
              <TableHeader><TableRow><TableHead>套餐分组</TableHead><TableHead>新购 (%)</TableHead><TableHead>续费 (%)</TableHead><TableHead>补差 (%)</TableHead><TableHead /></TableRow></TableHeader>
              <TableBody>
                <TableRow v-for="(r, i) in level.rates" :key="r.group">
                  <TableCell class="font-medium">
                    {{ r.group }}
                  </TableCell>
                  <TableCell><Input v-model.number="r.new" type="number" min="1" max="100" aria-label="新购" /></TableCell>
                  <TableCell><Input v-model.number="r.renew" type="number" min="1" max="100" aria-label="续费" /></TableCell>
                  <TableCell><Input v-model.number="r.upgrade" type="number" min="1" max="100" aria-label="补差" /></TableCell>
                  <TableCell>
                    <Button variant="ghost" size="icon-sm" :aria-label="'移除 ' + r.group" @click="level.rates.splice(i, 1)">
                      <Trash2 />
                    </Button>
                  </TableCell>
                </TableRow>
                <TableRow v-if="!level.rates.length">
                  <TableCell colspan="5" class="text-muted-foreground py-10 text-center">
                    此等级暂无套餐折扣
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <p class="text-muted-foreground px-6 py-4 text-sm">
              未添加的分组按原价购买。用户组倍率低于 1× 时，不再享受会员折扣。
            </p>
          </SettingGroup>
        </template>
        <template #sources>
          <SettingGroup title="充值来源" description="默认只显示已计入成长的记录。补偿、奖励和迁移余额请勿计入。">
            <div class="flex flex-wrap gap-2 px-4 py-3">
              <Input v-model="query" class="min-w-36 flex-1" placeholder="搜索用户、备注或 ID" aria-label="搜索充值来源" />
              <Select v-model="kind">
                <SelectTrigger aria-label="来源类型">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">
                    全部来源
                  </SelectItem>
                  <SelectItem v-for="(label, key) in kinds" :key="key" :value="String(key)">
                    {{ label }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <Select v-model="status">
                <SelectTrigger aria-label="计入状态">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="included">
                    已计入
                  </SelectItem><SelectItem value="pending">
                    未计入
                  </SelectItem>
                  <SelectItem value="selected">
                    本次选择
                  </SelectItem><SelectItem value="all">
                    全部状态
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Table class="tabular-nums">
              <TableHeader>
                <TableRow>
                  <TableHead class="w-10" /><TableHead>来源</TableHead><TableHead>用户 / 备注</TableHead>
                  <TableHead>创建时间</TableHead><TableHead class="text-right">
                    已兑换
                  </TableHead>
                  <TableHead class="text-right">
                    单笔金额 (¥)
                  </TableHead><TableHead>状态</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="s in filteredSources.slice(offset, offset + size)" :key="s.id">
                  <TableCell><Checkbox v-if="!s.included" v-model="selected[s.id]" :aria-label="'计入 ' + (s.label || s.id)" /></TableCell>
                  <TableCell>{{ kinds[s.kind] || s.kind }}</TableCell>
                  <TableCell class="w-full">
                    <button type="button" class="hover:text-action block max-w-48 truncate text-left font-medium xl:max-w-72" :title="s.label || s.id" @click="source = s">
                      {{ s.label || '批次 ' + s.id.slice(-8) }}
                    </button>
                  </TableCell>
                  <TableCell class="text-muted-foreground text-xs">
                    {{ s.createdAt ? date(s.createdAt) : '—' }}
                  </TableCell>
                  <TableCell class="text-right">
                    {{ s.kind === 'manual' ? '—' : s.count }}
                  </TableCell>
                  <TableCell class="text-right">
                    <Input v-if="s.kind === 'plan' && !s.included" v-model="s.amount" class="ml-auto w-24 text-right" inputmode="decimal" aria-label="每次兑换实收" />
                    <span v-else>{{ s.amount }}</span>
                  </TableCell>
                  <TableCell>
                    <Badge :variant="s.included || selected[s.id] ? 'secondary' : 'outline'">
                      {{ s.included ? '已计入' : selected[s.id] ? '待保存' : '未计入' }}
                    </Badge>
                  </TableCell>
                </TableRow>
                <TableRow v-if="!filteredSources.length">
                  <TableCell colspan="7" class="text-muted-foreground py-10 text-center">
                    暂无匹配记录，试试切换计入状态
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <DataPagination v-model:page="page" class="px-4 py-3" :page-size="size" :total="filteredSources.length" />
            <SettingRow label="本次新增" description="余额码按面额，套餐码按单次实收。选中的批次会计入历史和未来兑换。">
              <span class="text-sm">{{ Object.keys(data.batches).length }} 个批次 · {{ data.manual.length }} 笔人工充值</span>
            </SettingRow>
          </SettingGroup>
        </template>
      </SectionTabs>
      <Dialog :open="!!source" @update:open="!$event && (source = undefined)">
        <DialogContent v-if="source">
          <DialogHeader>
            <DialogTitle>{{ kinds[source.kind] }}</DialogTitle><DialogDescription class="break-all">
              {{ source.id }}
            </DialogDescription>
          </DialogHeader>
          <p class="text-sm break-all">
            {{ source.label || '无备注' }}
          </p>
        </DialogContent>
      </Dialog>
      <Dialog :open="!!detail" @update:open="!$event && (detail = undefined)">
        <DialogContent v-if="detail" class="max-h-[85dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{{ detail.name }} · Lv.{{ detail.state.level }}</DialogTitle>
            <DialogDescription class="break-all">
              {{ detail.id }}
            </DialogDescription>
          </DialogHeader>
          <p class="text-sm">
            历史最高 Lv.{{ detail.state.peak }} · 累计成长 {{ detail.state.growth }}
          </p>
          <Table v-if="detail.state.history.length">
            <TableHeader><TableRow><TableHead>时间</TableHead><TableHead>来源</TableHead><TableHead>成长值</TableHead><TableHead /></TableRow></TableHeader>
            <TableBody>
              <TableRow v-for="e in detail.state.history" :key="e.id">
                <TableCell>{{ date(e.at) }}</TableCell><TableCell>{{ e.source.startsWith('冲正') ? '退款冲正' : e.source }}</TableCell>
                <TableCell>{{ e.amount }}</TableCell>
                <TableCell class="text-right">
                  <span v-if="e.reversed">已冲正</span>
                  <Button v-else-if="!dirty && !preview && Number(e.amount) > 0" size="sm" variant="outline" @click="reason = ''; message = ''; reverse = e.id; detail = undefined">
                    退款冲正
                  </Button>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
          <p v-else class="text-muted-foreground text-sm">
            暂无计入成长的充值
          </p>
        </DialogContent>
      </Dialog>
      <Dialog v-model:open="confirm">
        <DialogContent>
          <DialogHeader><DialogTitle>保存成长体系</DialogTitle><DialogDescription>会员权益将{{ config.enabled?'启用':'关闭' }}。新增 {{ Object.keys(data.batches).length }} 个批次及 {{ data.manual.length }} 笔人工充值。请核实来源，保存后无法取消整个批次。</DialogDescription></DialogHeader><p v-if="message" role="alert" class="text-destructive text-sm">
            {{ message }}
          </p><DialogFooter>
            <Button :disabled="busy||!ready" @click="run('save')">
              确认保存
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog :open="!!reverse" @update:open="!$event&&(reverse='')">
        <DialogContent>
          <DialogHeader><DialogTitle>冲正这笔充值的成长值</DialogTitle><DialogDescription>仅在整笔退款已经完成后操作。将重新计算等级和保级余额，不会修改钱包或退还现金。</DialogDescription></DialogHeader><p class="break-all text-sm">
            流水 {{ reverse }}
          </p><Input v-model="reason" placeholder="填写退款原因" /><p v-if="message" role="alert" class="text-destructive text-sm">
            {{ message }}
          </p><DialogFooter>
            <Button variant="destructive" :disabled="busy||!reason.trim()||dirty" @click="run('reverse')">
              确认冲正
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </template>
  </div>
</template>

<style scoped>
:deep([data-slot=table-cell]), :deep([data-slot=table-head]) { padding: .625rem 1rem; }
:deep([data-slot=table-cell] input[type=number]) { min-width: 5rem; max-width: 7rem; }
</style>
