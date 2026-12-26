<script setup lang='ts'>
import { computed, onMounted, ref } from 'vue'
import { Orbit } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { date, membership } from '@/lib/membership'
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
  <main class="mx-auto max-w-5xl space-y-6">
    <header class="flex items-center justify-between">
      <h1 class="text-xl font-semibold">
        成长中心
      </h1><Button variant="outline" :disabled="busy" @click="load()">
        刷新
      </Button>
    </header>
    <p v-if="message" role="status">
      {{ message }}
    </p>
    <p v-if="!data && busy">
      正在读取会员权益…
    </p>
    <p v-if="data && !data.enabled" class="text-muted-foreground rounded-xl border p-8 text-center">
      成长体系尚未开放
    </p>
    <template v-if="data?.enabled && state && level">
      <section class="bg-card relative overflow-hidden rounded-2xl border p-6">
        <Orbit aria-hidden="true" class="pointer-events-none absolute -right-10 -top-16 size-64 opacity-5" />
        <div class="text-muted-foreground flex gap-2 text-xs font-medium tracking-widest">
          <Orbit class="size-4" />星轨计划
        </div>
        <h2 class="my-3 text-2xl font-bold">
          Lv.{{ state.level }} {{ level.name }}
        </h2>
        <div class="grid gap-6 sm:grid-cols-2">
          <div class="space-y-3">
            <div class="flex justify-between text-sm">
              累计成长值 <b>{{ state.growth }} {{ next ? '/ '+next.threshold : '' }}</b>
            </div>
            <Progress :model-value="next?Math.min(100,100*Number(state.growth)/next.threshold):100" />
            <p class="text-muted-foreground text-sm">
              历史最高 Lv.{{ state.peak }} · {{ next?'距离 '+next.name+' 还差 '+Number((next.threshold-Number(state.growth)).toFixed(2)):'历史已达最高等级' }}
            </p>
          </div>
          <div class="space-y-3">
            <div class="flex justify-between text-sm">
              保级余额 <b>¥{{ state.balance }} {{ level.keep?'/ '+level.keep:'' }}</b>
            </div>
            <Progress :model-value="level.keep?Math.min(100,100*Number(state.balance)/level.keep):100" />
            <p class="text-muted-foreground text-sm">
              {{ state.assessment?state.assessment+' 月末考核':'当前等级无需保级' }} · 本月计入 ¥{{ state.monthPaid }}
            </p>
            <p v-if="restore" class="text-sm">
              本月再充值 ¥{{ Number((restore.keep-Number(state.monthPaid)).toFixed(2)) }} 可恢复至 {{ restore.name }}，恢复后不再享受保护期。
            </p>
          </div>
        </div>
      </section>
      <section class="space-y-3">
        <h2 class="font-semibold">
          我的权益
        </h2>
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <div class="rounded-xl border p-4">
            <p class="text-muted-foreground text-sm">
              钱包按量
            </p><strong class="text-xl">{{ level.wallet/100 }}×</strong>
          </div>
          <div v-for="r in level.rates" :key="r.group" class="rounded-xl border p-4">
            <strong>{{ r.group }}</strong><p class="mt-1 text-sm">
              新购 {{ r.new }}% · 续费 {{ r.renew }}% · 升级 {{ r.upgrade }}%
            </p>
          </div>
          <div v-if="level.draws" class="rounded-xl border p-4">
            每月充值达标赠 {{ level.draws }} 抽<Button v-if="state.chances" :disabled="busy" size="sm" class="ml-2" @click="load(true)">
              领取
            </Button><p class="text-muted-foreground text-xs">
              {{ state.chances?'领取至当前工作区，每人每月一次':Number(state.monthPaid)>=level.keep?'本月已领取':'本月有效充值满 ¥'+level.keep+' 可领取' }}
            </p>
          </div>
        </div>
        <p class="text-muted-foreground text-sm">
          购买百分比表示实付比例。购买按会员价与活动价中的较低金额结算。用户组倍率低于 1× 时，会员购买和钱包按量折扣均不生效。钱包按量优惠不适用于托管渠道，也不影响套餐扣额。低谷时取更低倍率，高峰按时段倍率叠加。
        </p>
      </section>
      <section class="overflow-auto rounded-xl border">
        <table class="w-full whitespace-nowrap text-left text-sm">
          <thead><tr><th>等级</th><th>累计成长</th><th>每月保级</th><th>钱包倍率</th><th>达标赠抽</th></tr></thead><tbody>
            <tr v-for="(l,i) in data.levels" :key="i" :class="{'bg-muted':i===state.level}">
              <td>Lv.{{ i }} {{ l.name }}</td><td>{{ l.threshold }}</td><td>{{ l.keep?'¥'+l.keep:'永久' }}</td><td>{{ l.wallet/100 }}×</td><td>{{ l.draws }}</td>
            </tr>
          </tbody>
        </table>
      </section>
      <p class="text-muted-foreground text-sm">
        同一人关联的工作区共享成长。每 1 元有效充值累计 1 成长值。首次升级当月及次月免考核。北京时间月底从保级余额扣除当级要求，不足则降一级，按新等级能扣则扣。余额最多保存当前等级 4 个月的金额。按当月充值恢复历史等级不重获保护。历史初始化金额只计成长，退款会冲正对应记录。
      </p>
      <section>
        <h2 class="mb-2 font-semibold">
          成长流水
        </h2><p v-if="!state.history?.length" class="text-muted-foreground text-sm">
          暂无真实充值记录
        </p>
        <div v-for="e in state.history" :key="e.id" class="flex items-center justify-between border-b py-3 text-sm">
          <div>
            {{ e.source.startsWith('冲正')?'充值冲正':e.source }} {{ e.reversed?'· 已冲正':'' }}<p class="text-muted-foreground text-xs">
              {{ date(e.at) }}
            </p>
          </div><b>{{ Number(e.amount)>0?'+':'' }}{{ e.amount }}</b>
        </div>
      </section>
    </template>
  </main>
</template>
<style scoped>td,th{padding:.8rem 1rem;border-bottom:1px solid var(--border)}</style>
