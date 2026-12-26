<script setup lang='ts'>
import type { Member, Membership, Source } from '@/lib/membership'
import { computed, onMounted, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { date, membership, stage, memberImport, validateImport } from '@/lib/membership'
import { fetchAllPlans } from '@/lib/endpoints'
import { errorMessage } from '@/lib/api'

const config = ref<Membership>()
const sources = ref<Source[]>([])
const members = ref<Member[]>([])
const groups = ref<string[]>([])
const selected = ref<Record<string, boolean>>({})
const tab = ref('levels')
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
const filtered = computed(() => shown.value.filter(m => (m.name + m.id).toLowerCase().includes(search.value.toLowerCase())))
const filteredSources = computed(() => sources.value.filter(s => (s.label + s.id + s.amount).toLowerCase().includes(search.value.toLowerCase())))

async function load() {
  const [a, p] = await Promise.all([membership.admin(), fetchAllPlans()])
  for (const item of a.config.levels)
    item.rates ??= []
  config.value = a.config
  sources.value = a.sources ?? []
  original.value = a.members ?? []
  selected.value = {}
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
  <main :inert="busy" class="space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-xl font-semibold">
        成长体系
      </h1>
      <div class="flex flex-wrap items-center gap-3">
        <label v-if="config" class="flex items-center gap-2 text-sm"><Switch v-model="config.enabled" />启用会员</label>
        <Button v-if="!config||dirty||preview" variant="ghost" :disabled="busy" @click="run('load')">
          {{ config?'放弃编辑':'重试' }}
        </Button>
        <Button variant="outline" :disabled="busy||!config" @click="run('preview')">
          预览等级
        </Button>
        <Button :disabled="busy||!ready" @click="message='';confirm=true">
          保存配置
        </Button>
      </div>
    </header>
    <p v-if="message||preview" role="status" class="rounded-lg border p-3 text-sm">
      {{ message || (ready ? '预览已生成，尚未写入。' : '配置已变更，预览已失效。当前显示已保存的流水，请重新预览。') }}
    </p>
    <template v-if="config">
      <Tabs v-model="tab" @update:model-value="search=''">
        <TabsList>
          <TabsTrigger value="levels">
            等级与权益
          </TabsTrigger><TabsTrigger value="sources">
            充值来源
          </TabsTrigger><TabsTrigger value="members">
            会员与流水
          </TabsTrigger>
        </TabsList>
      </Tabs>
      <section v-if="tab==='levels'" class="space-y-4">
        <p class="text-muted-foreground text-sm">
          先配置等级和套餐分组，再到充值来源勾选历史记录。预览后才能保存。首次启用前的充值只计成长。启用后锁定门槛，防止追溯重算。
        </p>
        <div class="overflow-auto rounded-xl border">
          <table class="w-full whitespace-nowrap text-left text-sm">
            <thead><tr><th>等级</th><th>名称</th><th>成长门槛</th><th>每月保级（元）</th><th>按量 %</th><th>达标赠抽</th></tr></thead><tbody>
              <tr v-for="(l,i) in config.levels" :key="i" :class="{'bg-muted':i===active}">
                <td>
                  <Button variant="ghost" :disabled="!i" @click="active=i">
                    Lv.{{ i }}
                  </Button>
                </td><td><Input v-model="l.name" class="min-w-36" aria-label="等级名称" /></td>
                <td><Input v-model.number="l.threshold" type="number" min="0" :disabled="!i||stage(config.started)" aria-label="成长门槛" /></td><td><Input v-model.number="l.keep" type="number" min="0" :disabled="!i||stage(config.started)" aria-label="每月保级" /></td>
                <td><Input v-model.number="l.wallet" type="number" min="1" max="100" :disabled="!i" aria-label="钱包按量百分比" /></td><td><Input v-model.number="l.draws" type="number" :disabled="!l.keep&&!l.draws" min="0" max="100" aria-label="达标赠抽" /></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="level" class="space-y-4 rounded-xl border p-4">
          <div class="flex flex-wrap items-center gap-3">
            <h2 class="font-semibold">
              购买折扣
            </h2>
            <Select :model-value="String(active)" @update:model-value="active=Number($event)">
              <SelectTrigger><SelectValue /></SelectTrigger><SelectContent>
                <SelectItem v-for="(l,i) in config.levels.slice(1)" :key="i" :value="String(i+1)">
                  Lv.{{ i+1 }} {{ l.name }}
                </SelectItem>
              </SelectContent>
            </Select>
            <Select :key="active+'-'+level.rates.length" @update:model-value="addGroup">
              <SelectTrigger><SelectValue placeholder="添加套餐分组" /></SelectTrigger><SelectContent>
                <SelectItem v-for="g in groups" :key="g" :value="g" :disabled="level.rates.some(r=>r.group===g)">
                  {{ g }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <p class="text-sm text-muted-foreground">
            填写实付百分比，例如 95 表示 95 折。未配置分组不提供会员优惠。用户组倍率低于 1× 时不参与购买或按量折扣。活动价与会员价取低，隐藏套餐不参与。
          </p>
          <div v-for="(r,i) in level.rates" :key="r.group" class="grid grid-cols-2 items-end gap-3 text-sm sm:grid-cols-5">
            <strong>{{ r.group }}</strong>
            <label>新购 %<Input v-model.number="r.new" type="number" /></label><label>续费 %<Input v-model.number="r.renew" type="number" /></label><label>补差 %<Input v-model.number="r.upgrade" type="number" /></label><Button variant="outline" @click="level.rates.splice(i,1)">
              移除
            </Button>
          </div>
        </div>
      </section>
      <section v-else-if="tab==='sources'" class="space-y-3">
        <p class="text-sm text-muted-foreground">
          只勾选真实收款。余额码按面额，套餐码按每次兑换实收。勾选会覆盖该批次历史和未来兑换，保存后如有退款请在流水中冲正。
        </p>
        <div class="flex flex-wrap items-center gap-3 text-sm">
          <Input v-model="search" class="flex-1" placeholder="搜索备注、金额或 ID" /><span>已选 {{ Object.keys(data.batches).length }} 个批次 · {{ data.manual.length }} 笔人工充值</span>
        </div>
        <p v-if="!filteredSources.length" class="text-muted-foreground py-6 text-center text-sm">
          暂无匹配来源
        </p>
        <div v-for="s in filteredSources" :key="s.id" class="flex flex-wrap items-center gap-3 rounded-lg border p-3 text-sm">
          <Checkbox :model-value="s.included||!!selected[s.id]" :disabled="s.included" :aria-label="'计入成长 '+(s.label||s.id)" @update:model-value="selected[s.id]=$event===true" />
          <div class="min-w-40 flex-1">
            <b>{{ s.kind==='manual'?'人工入账':s.kind==='plan'?'套餐码':'余额码' }} · {{ s.label||'无备注' }}</b><p class="text-muted-foreground break-all text-xs">
              {{ s.createdAt?date(s.createdAt)+" · ":"" }}{{ s.id }}
            </p>
          </div>
          <span v-if="s.kind!=='manual'">已兑 {{ s.count }} 次</span>
          <Input v-if="s.kind==='plan'&&selected[s.id]&&!s.included" v-model="s.amount" inputmode="decimal" class="w-32" placeholder="实收金额" aria-label="每次兑换实收金额" /><span v-else>¥{{ s.amount }}</span><b v-if="s.included">已纳入</b>
        </div>
      </section>
      <section v-else class="space-y-3">
        <b>{{ ready?'待保存预览':preview?'配置已改，请重新预览':'当前记录' }} · {{ shown.length }} 人</b>
        <div class="flex flex-wrap gap-2">
          <span v-for="(_,i) in config.levels" :key="i" class="rounded-md border px-3 py-2 text-sm">Lv.{{ i }} {{ shown.filter(m=>m.state.level===i).length }} 人</span>
        </div>
        <Input v-model="search" placeholder="搜索名称或用户 ID" />
        <details v-for="m in filtered" :key="m.id" class="rounded-lg border p-3 text-sm">
          <summary class="cursor-pointer">
            Lv.{{ m.state.level }} {{ m.name }} 成长值 {{ m.state.growth }} 保级余额 ¥{{ m.state.balance }} {{ m.state.assessment }}
          </summary>
          <p class="text-muted-foreground my-2 break-all">
            {{ m.id }}
          </p>
          <div v-for="e in m.state.history" :key="e.id" class="flex flex-wrap items-center gap-3 border-t py-2">
            <span class="flex-1 break-all">{{ date(e.at) }} · {{ e.source }} · {{ e.amount }} {{ e.reversed?'已冲正':'' }}</span><Button v-if="!dirty&&!preview&&!e.reversed&&Number(e.amount)>0" size="sm" variant="outline" @click="reason='';message='';reverse=e.id">
              退款冲正
            </Button>
          </div>
        </details>
      </section>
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
  </main>
</template>
<style scoped>td,th{padding:.6rem;border-bottom:1px solid var(--border)}td :deep(input){min-width:5rem}</style>
