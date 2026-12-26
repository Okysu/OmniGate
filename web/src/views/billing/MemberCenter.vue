<script setup lang='ts'>
import { computed, onMounted, ref } from 'vue'
import { RefreshCw } from '@lucide/vue'
import PageHeader from '@/components/PageHeader.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Badge } from '@/components/ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { membership } from '@/lib/membership'
import { errorMessage } from '@/lib/api'

const data = ref<Awaited<ReturnType<typeof membership.me>>>()
const state = computed(() => data.value?.state)
const level = computed(() => data.value?.levels?.[state.value?.level ?? 0])
const next = computed(() => data.value?.levels?.[(state.value?.peak ?? 0) + 1])
const restore = computed(() => state.value && state.value.level < state.value.peak ? data.value?.levels[state.value.level + 1] : undefined)
const busy = ref(false)
const message = ref('')

async function load(draw = false) {
  busy.value = true
  message.value = ''
  try {
    if (draw) {
      await membership.draw()
      if (state.value)
        state.value.chances = 0
    }
    data.value = await membership.me()
    if (draw)
      message.value = '赠抽已到账，请到活动中心查看。'
  }
  catch (e) {
    message.value = errorMessage(e)
  }
  finally {
    busy.value = false
  }
}
onMounted(() => load())
</script>
<template>
  <div class="min-w-0 space-y-6">
    <PageHeader title="成长中心" description="星轨计划 · 每 1 元有效充值累计 1 成长值，关联工作区共享等级。">
      <template #actions>
        <Button size="sm" variant="outline" :disabled="busy" @click="load()">
          <RefreshCw :class="{ 'animate-spin': busy }" />刷新
        </Button>
      </template>
    </PageHeader>
    <p v-if="message" role="status">
      {{ message }}
    </p>
    <p v-if="!data && busy">
      正在读取会员权益…
    </p>
    <p v-if="data && !data.enabled" class="text-muted-foreground">
      成长体系尚未开放
    </p>
    <template v-if="data?.enabled && state && level">
      <SettingGroup :title="'Lv.' + state.level + ' ' + level.name" :description="'历史最高 Lv.' + state.peak + ' · 本月有效充值 ¥' + state.monthPaid">
        <div class="grid gap-6 px-6 py-5 md:grid-cols-2">
          <div class="space-y-3">
            <div class="flex justify-between text-sm">
              累计成长值 <b>{{ state.growth }} {{ next ? '/ ' + next.threshold : '' }}</b>
            </div>
            <Progress :model-value="next ? Math.min(100, 100 * Number(state.growth) / next.threshold) : 100" />
            <p class="text-muted-foreground text-sm">
              {{ next ? '距离 ' + next.name + ' 还差 ' + Number((next.threshold - Number(state.growth)).toFixed(2)) : '已达到最高成长门槛' }}
            </p>
          </div>
          <div class="space-y-3">
            <div class="flex justify-between text-sm">
              保级余额 <b>¥{{ state.balance }}</b>
            </div>
            <Progress v-if="level.keep" :model-value="Math.min(100, 100 * Number(state.balance) / level.keep)" />
            <p class="text-muted-foreground text-sm">
              {{ state.assessment ? state.assessment + ' 月末考核，保级需要 ¥' + level.keep : '当前等级无需保级' }}
            </p>
            <p v-if="restore" class="text-sm">
              本月再充值 ¥{{ Number((restore.keep - Number(state.monthPaid)).toFixed(2)) }} 可恢复至 {{ restore.name }}。
            </p>
          </div>
        </div>
        <SettingRow label="钱包按量" description="低谷优惠取更低价，高峰加价照常叠加。托管渠道及套餐用量除外。">
          <span class="text-sm font-medium">{{ level.wallet }}% 实付</span>
        </SettingRow>
        <SettingRow v-if="level.draws" :label="'达标赠抽 · ' + level.draws + ' 次'" :description="state.chances ? '领取至当前工作区，每人每月一次' : Number(state.monthPaid) >= level.keep ? '本月已领取' : '本月有效充值满 ¥' + level.keep + ' 可领取'">
          <Button v-if="state.chances" :disabled="busy" size="sm" @click="load(true)">
            领取
          </Button>
        </SettingRow>
      </SettingGroup>
      <SettingGroup title="套餐权益" description="下表为实付比例，会员价与活动价取低。用户组倍率低于 1× 时，会员购买和按量折扣均不生效。">
        <Table v-if="level.rates?.length" class="tabular-nums">
          <TableHeader><TableRow><TableHead>套餐分组</TableHead><TableHead>新购</TableHead><TableHead>续费</TableHead><TableHead>升级补差</TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="r in level.rates" :key="r.group">
              <TableCell class="font-medium">
                {{ r.group }}
              </TableCell><TableCell>{{ r.new }}%</TableCell><TableCell>{{ r.renew }}%</TableCell><TableCell>{{ r.upgrade }}%</TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p v-else class="text-muted-foreground px-6 py-4 text-sm">
          当前等级暂无套餐折扣
        </p>
      </SettingGroup>
      <SettingGroup title="等级规则" description="首次升级当月及次月免考核。恢复历史等级不重复享受保护期。">
        <Table class="tabular-nums">
          <TableHeader>
            <TableRow>
              <TableHead>等级</TableHead><TableHead>累计成长</TableHead><TableHead>每月保级</TableHead><TableHead>钱包实付</TableHead><TableHead v-if="data.levels.some(l => l.draws)">
                达标赠抽
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="(l, i) in data.levels" :key="i" :class="{ 'bg-action/5': i === state.level }">
              <TableCell>
                Lv.{{ i }} {{ l.name }} <Badge v-if="i === state.level" variant="secondary">
                  当前
                </Badge>
              </TableCell>
              <TableCell>{{ l.threshold }}</TableCell><TableCell>{{ l.keep ? '¥' + l.keep : '免保级' }}</TableCell><TableCell>{{ l.wallet }}%</TableCell><TableCell v-if="data.levels.some(item => item.draws)">
                {{ l.draws }}
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p class="text-muted-foreground px-6 py-4 text-sm leading-relaxed">
          北京时间月底从保级余额扣除当级要求，不足则降一级，够新等级时按新等级扣除。最多储备 4 个月。历史初始化金额只计成长，退款会扣回对应成长值。
        </p>
      </SettingGroup>
    </template>
  </div>
</template>
<style scoped>
:deep([data-slot=table-cell]), :deep([data-slot=table-head]) { padding: .75rem 1.5rem; }
</style>
