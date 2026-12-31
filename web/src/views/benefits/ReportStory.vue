<script setup lang="ts">
/** Annual report: one screen per fact, then the poster and the gifts of the page. */
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { ArrowDown, Image as ImageIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import VendorMark from '@/components/plaza/VendorMark.vue'
import { useCurrency } from '@/composables/useCurrency'
import { useSite } from '@/composables/useSite'
import { blockAllowed, sampleCampaigns, type Block, type Progress, type Topic } from '@/lib/benefitPages'
import type { PublicCampaign } from '@/lib/benefits'
import { formatNumber } from '@/lib/format'
import { busiestDay, chineseCount, chineseDate, latestNight, monthlyRequests, peakHour, reportLines, yearWeeks, type AnnualReport, type ReportLines } from '@/lib/annualReport'
import ReportPoster from './ReportPoster.vue'
import TopicArt from './TopicArt.vue'
import TopicRewards from './TopicRewards.vue'

const props = defineProps<{
  page: Topic
  campaigns: PublicCampaign[]
  member: boolean
  report?: AnnualReport
  lines?: ReportLines
  loading?: boolean
  preview?: boolean
  name?: string
  progress?: Progress
  invited?: number
  counts?: Record<string, number>
  available?: Record<string, number>
}>()
const { money } = useCurrency()
const { siteName } = useSite()
const now = ref(Date.now())
const timer = setInterval(() => (now.value = Date.now()), 30_000)
onBeforeUnmount(() => clearInterval(timer))

const r = computed(() => props.report)
const year = computed(() => props.page.report?.year ?? new Date().getFullYear())
const text = computed(() => (r.value ? { ...reportLines(r.value, siteName.value), ...props.lines } : null))
const tokens = computed(() => chineseCount(r.value?.tokens ?? 0))
const peak = computed(() => (r.value ? busiestDay(r.value) : null))
const months = computed(() => (r.value ? monthlyRequests(r.value) : []))
const weeks = computed(() => (r.value ? yearWeeks(r.value) : []))
const cacheShare = computed(() => (r.value?.tokens ? Math.round((100 * r.value.cacheReadTokens) / r.value.tokens) : 0))
const height = (n: number, all: number[]) => `${Math.max(n ? 3 : 0, (100 * n) / Math.max(1, ...all))}%`

function items(b: Block) {
  if (props.preview && !b.ids.length) return sampleCampaigns(b)
  return b.ids.flatMap(id => props.campaigns.filter(c => c.id === id))
}
const gifts = computed(() => props.page.blocks.filter(b => b.kind === 'campaigns' && items(b).length && blockAllowed(b, b.ids, props)))
const slides = computed(() => {
  const list = ['cover']
  if (r.value?.requests) {
    list.push('days', 'tokens')
    if (r.value.models.length) list.push('models')
    list.push('hours', 'peak')
    if (r.value.clients.length || cacheShare.value) list.push('partner')
    list.push('persona')
  }
  else if (r.value) {
    list.push('empty')
  }
  if (gifts.value.length) list.push('gifts')
  return list
})

const scroller = useTemplateRef('scroller')
const seen = ref(new Set(['cover']))
const active = ref('cover')
let observer: IntersectionObserver | undefined
function observe() {
  observer?.disconnect()
  observer = new IntersectionObserver((entries) => {
    for (const e of entries) {
      const id = (e.target as HTMLElement).dataset.slide!
      if (e.isIntersecting) {
        seen.value.add(id)
        active.value = id
      }
    }
  }, { root: scroller.value, rootMargin: '-45% 0px -45% 0px' })
  scroller.value?.querySelectorAll('[data-slide]').forEach(el => observer!.observe(el))
}
onMounted(observe)
watch(slides, observe, { flush: 'post' })
onBeforeUnmount(() => observer?.disconnect())
function go(id: string) {
  const target = scroller.value?.querySelector<HTMLElement>(`[data-slide="${id}"]`)
  // Only the story scrolls, not the page around an editor preview.
  scroller.value?.scrollTo({ top: target?.offsetTop ?? 0, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
}
const names: Record<string, string> = { cover: '封面', days: '相伴的日子', tokens: '用量', models: '常用模型', hours: '活跃时段', peak: '最忙的一天', partner: '搭档', persona: '年度称号', empty: '新的开始', gifts: '礼物' }
// Each screen has its own light, and the camera drifts across the artwork.
const moods: Record<string, string> = { days: '#0c2a52', tokens: '#3a1c62', models: '#0b3f45', hours: '#0a1030', peak: '#5c1f2b', partner: '#123f2f', persona: '#2a1f5c', empty: '#0c2a52', gifts: '#4a2a18' }
const drift = computed(() => {
  const i = slides.value.indexOf(active.value)
  return i > 0 ? `scale(1.3) translate(${(6 - (12 * i) / slides.value.length).toFixed(1)}%, ${i % 2 ? 3 : -4}%)` : undefined
})
const poster = ref(false)
</script>

<template>
  <div class="story relative isolate size-full overflow-hidden bg-black text-white" :style="{ '--accent-page': page.color, '--round-page': page.radius + 'px' }">
    <TopicArt :banner="page.banner" :cover="page.cover" :color="page.color" :focus="page.focus" class="art -z-20" :style="{ transform: drift }" />
    <div class="absolute inset-0 -z-10 bg-gradient-to-b from-black/45 via-black/15 to-black/75" />
    <div class="absolute inset-0 -z-10 transition-[opacity,background-color] duration-1000" :style="{ backgroundColor: moods[active] ?? '#000', opacity: active === 'cover' ? 0 : active === 'persona' ? 0.55 : 0.8 }" />
    <div class="absolute inset-x-0 top-0 z-10">
      <slot name="nav" />
    </div>
    <nav v-if="slides.length > 1" aria-label="报告页码" class="absolute top-1/2 right-2 z-10 -translate-y-1/2 sm:right-5">
      <button v-for="id in slides" :key="id" type="button" class="group flex size-6 items-center justify-center rounded-full outline-none focus-visible:ring-2 focus-visible:ring-white" :aria-label="names[id]" :aria-current="active === id ? 'true' : undefined" @click="go(id)">
        <span class="w-1.5 rounded-full bg-white transition-all" :class="active === id ? 'h-4' : 'h-1.5 opacity-45 group-hover:opacity-80'" />
      </button>
    </nav>

    <div ref="scroller" class="scroller size-full overflow-y-auto" tabindex="0" :aria-label="page.title">
      <section data-slide="cover" class="slide seen">
        <div class="box cover">
          <p class="year" aria-hidden="true">
            {{ year }}
          </p>
          <h1 class="text-4xl font-semibold tracking-tight text-balance sm:text-6xl">
            {{ page.title }}
          </h1>
          <p class="mt-5 max-w-xl text-base leading-7 text-white/85 sm:text-lg">
            {{ page.summary }}
          </p>
          <Button v-if="!member && !preview" as-child size="lg" class="mt-9 bg-white px-7 text-black hover:bg-white/90">
            <RouterLink :to="{ path: '/login', query: { redirect: $route.fullPath } }">
              登录查看我的报告
            </RouterLink>
          </Button>
          <Button v-else size="lg" class="mt-9 bg-white px-7 text-black hover:bg-white/90" :disabled="!report" @click="go(slides[1]!)">
            {{ report ? '打开我的一年' : loading ? '正在翻看你的一年…' : '报告暂时打不开' }}<ArrowDown v-if="report" />
          </Button>
        </div>
      </section>

      <template v-if="r && text">
        <section v-if="slides.includes('days')" data-slide="days" class="slide" :class="{ seen: seen.has('days') }">
          <div class="box">
            <p class="lead">
              {{ name ? name + '，' : '' }}这一年你来过
            </p>
            <p class="big">
              {{ r.activeDays }}<small>天</small>
            </p>
            <p class="line">
              {{ text.days }}
            </p>
            <div class="viz overflow-x-auto pb-1" role="img" :aria-label="`${year} 年有 ${r.activeDays} 天使用过`">
              <div class="flex w-full min-w-[34rem] gap-[3px]">
                <div v-for="(week, i) in weeks" :key="i" class="grid flex-1 grid-rows-7 content-start gap-[3px]">
                  <span v-for="(d, k) in week" :key="k" class="aspect-square rounded-[2px]" :class="d ? ['bg-white/10', 'bg-[#ffd796]/30', 'bg-[#ffd796]/50', 'bg-[#ffd796]/75', 'bg-[#ffd796]'][d.level] : ''" :title="d ? chineseDate(d.date) : undefined" />
                </div>
              </div>
            </div>
            <p class="note">
              最长连续 {{ r.streak }} 天。{{ r.detailSince ? `${chineseDate(r.detailSince)}之前的详细记录已清理，只统计了使用天数和消费。` : '' }}
            </p>
          </div>
        </section>

        <section v-if="slides.includes('tokens')" data-slide="tokens" class="slide" :class="{ seen: seen.has('tokens') }">
          <div class="box">
            <p class="lead">
              你和模型交换了
            </p>
            <p class="big">
              {{ tokens.value }}<small>{{ tokens.unit }} Token</small>
            </p>
            <p class="line">
              {{ text.tokens }}
            </p>
            <dl class="viz grid grid-cols-2 gap-x-6 gap-y-5 sm:grid-cols-4">
              <div><dt>成功请求</dt><dd>{{ formatNumber(r.requests) }}</dd></div>
              <div v-if="Number(r.spent) > 0">
                <dt>消费，含套餐用量</dt><dd>{{ money(r.spent) }}</dd>
              </div>
              <div v-if="r.images">
                <dt>生成图片</dt><dd>{{ formatNumber(r.images) }}</dd>
              </div>
              <div v-if="r.beats != null && r.beats > 0.5">
                <dt>消费超过的用户</dt><dd>{{ Math.floor(r.beats * 100) }}%</dd>
              </div>
            </dl>
          </div>
        </section>

        <section v-if="slides.includes('models')" data-slide="models" class="slide" :class="{ seen: seen.has('models') }">
          <div class="box">
            <p class="lead">
              试过 {{ r.modelCount }} 个模型，最常找的是
            </p>
            <p class="flex items-center gap-4 text-3xl font-semibold tracking-tight break-all sm:text-5xl">
              <VendorMark vendor="" :model="r.models[0]!.name" size="lg" class="hidden sm:flex" />{{ r.models[0]!.name }}
            </p>
            <p class="line">
              {{ text.models }}
            </p>
            <ol class="viz space-y-4">
              <li v-for="(m, i) in r.models" :key="m.name">
                <div class="mb-1.5 flex justify-between gap-4 text-sm">
                  <span class="min-w-0 truncate">{{ m.name }}</span><span class="tabular-nums">{{ formatNumber(m.requests) }} 次</span>
                </div>
                <div class="h-2 overflow-hidden rounded-full bg-white/15">
                  <div class="h-full rounded-full" :class="i ? 'bg-white/60' : 'bg-[#ffd796]'" :style="{ width: height(m.requests, r.models.map(x => x.requests)) }" />
                </div>
              </li>
            </ol>
          </div>
        </section>

        <section data-slide="hours" class="slide" :class="{ seen: seen.has('hours') }">
          <div class="box">
            <p class="lead">
              {{ r.nightDays ? '最晚的一次，是' : '你最活跃的时候，是' }}
            </p>
            <p class="text-3xl font-semibold tracking-tight sm:text-5xl">
              {{ r.nightDays ? latestNight(r) : peakHour(r) + ' 点到 ' + (peakHour(r) + 1) + ' 点' }}
            </p>
            <p class="line">
              {{ text.hours }}
            </p>
            <div class="viz">
              <div class="flex h-44 items-end gap-1" role="img" :aria-label="`一天中 ${peakHour(r)} 点最活跃`">
                <span v-for="(n, i) in r.hours" :key="i" class="flex-1 rounded-t-sm" :class="i === peakHour(r) ? 'bg-[#ffd796]' : 'bg-white/35'" :style="{ height: height(n, r.hours) }" :title="`${i} 点 · ${n} 次`" />
              </div>
              <div class="mt-2 flex justify-between text-xs text-white/70 tabular-nums">
                <span>0 点</span><span>6 点</span><span>12 点</span><span>18 点</span><span>24 点</span>
              </div>
            </div>
            <p class="note">
              {{ r.nightDays ? `有 ${r.nightDays} 天过了零点还在线，${peakHour(r)} 点最活跃。` : '没有一天熬过零点。' }}
            </p>
          </div>
        </section>

        <section v-if="peak" data-slide="peak" class="slide" :class="{ seen: seen.has('peak') }">
          <div class="box">
            <p class="lead">
              最忙的一天，是 {{ chineseDate(peak.date) }}
            </p>
            <p class="big">
              {{ formatNumber(peak.requests) }}<small>次请求</small>
            </p>
            <p class="line">
              {{ text.peak }}
            </p>
            <div class="viz flex gap-1.5 sm:gap-3" role="img" aria-label="每月请求数">
              <div v-for="(n, i) in months" :key="i" class="flex-1 text-center">
                <div class="flex h-44 items-end">
                  <span class="w-full rounded-t-sm" :class="i + 1 === Number(peak.date.slice(5, 7)) ? 'bg-[#ffd796]' : 'bg-white/35'" :style="{ height: height(n, months) }" :title="`${i + 1} 月 · ${n} 次`" />
                </div>
                <span class="mt-2 block text-xs text-white/70">{{ i + 1 }}<span class="hidden sm:inline"> 月</span></span>
              </div>
            </div>
          </div>
        </section>

        <section v-if="slides.includes('partner')" data-slide="partner" class="slide" :class="{ seen: seen.has('partner') }">
          <div class="box">
            <template v-if="r.clients.length">
              <p class="lead">
                陪你最久的搭档
              </p>
              <p class="text-4xl font-semibold tracking-tight sm:text-6xl">
                {{ r.clients[0]!.name }}
              </p>
            </template>
            <template v-else>
              <p class="lead">
                缓存替你记住了
              </p>
              <p class="big">
                {{ cacheShare }}<small>% 的内容</small>
              </p>
            </template>
            <p class="line">
              {{ text.partner }}
            </p>
            <dl class="viz grid grid-cols-2 gap-6">
              <div v-for="c in r.clients" :key="c.name">
                <dt>{{ c.name }}</dt><dd>{{ formatNumber(c.requests) }} 次</dd>
              </div>
              <div v-if="cacheShare">
                <dt>缓存命中的 Token</dt><dd>{{ Object.values(chineseCount(r.cacheReadTokens)).join(' ') }}</dd>
              </div>
            </dl>
          </div>
        </section>

        <section v-if="slides.includes('persona')" data-slide="persona" class="slide" :class="{ seen: seen.has('persona') }">
          <div class="box">
            <p class="lead">
              {{ year }}，你是
            </p>
            <p class="text-5xl font-semibold tracking-tight sm:text-7xl">
              {{ text.persona }}
            </p>
            <p class="line">
              {{ text.closing }}
            </p>
            <div class="viz flex flex-wrap items-center gap-3">
              <Button size="lg" class="bg-white px-6 text-black hover:bg-white/90" @click="poster = true">
                <ImageIcon />生成我的海报
              </Button>
              <Button v-if="gifts.length" size="lg" variant="ghost" class="text-white hover:bg-white/15 hover:text-white" @click="go('gifts')">
                还有一份礼物<ArrowDown />
              </Button>
            </div>
            <p v-if="lines && Object.keys(lines).length" class="note">
              部分文案由 AI 根据你的年度汇总数据撰写。
            </p>
          </div>
        </section>

        <section v-if="slides.includes('empty')" data-slide="empty" class="slide" :class="{ seen: seen.has('empty') }">
          <div class="box">
            <p class="text-4xl font-semibold tracking-tight sm:text-6xl">
              {{ r.activeDays ? '你的足迹留在了更早的日子' : '故事还没开始写' }}
            </p>
            <p class="line">
              {{ r.activeDays ? `这一年你来过 ${r.activeDays} 天，当时的详细记录已清理。明年的报告会完整得多。` : '今年还没有成功的请求。现在发出第一个，明年这里就有你的一整年。' }}
            </p>
            <Button as-child size="lg" class="viz w-fit bg-white px-6 text-black hover:bg-white/90">
              <RouterLink to="/console/keys">
                创建密钥
              </RouterLink>
            </Button>
          </div>
        </section>
      </template>

      <section v-if="gifts.length" data-slide="gifts" class="slide" :class="{ seen: seen.has('gifts') }">
        <div class="box">
          <p class="lead mb-5">
            谢谢你的这一年，请收下
          </p>
          <div v-for="(b, i) in gifts" :key="i" class="gifts bg-background text-foreground mb-5 rounded-2xl p-5 sm:p-8">
            <TopicRewards
              :title="b.title" :items="items(b)" :start="page.startsAt" :display="b.display" :recharge="progress?.recharge" :invited="invited"
              :counts="counts" :available="available" :member="member" :now="now" :preview="preview"
            />
          </div>
        </div>
      </section>
    </div>
    <ReportPoster v-if="r && text" v-model:open="poster" :page="page" :report="r" :persona="text.persona" :closing="text.closing" :name="name" />
  </div>
</template>

<style scoped>
.scroller { scroll-snap-type: y proximity; scrollbar-width: none; outline: none; }
.scroller::-webkit-scrollbar { display: none; }
.art { transition: transform 1.6s cubic-bezier(.2, .7, .2, 1); }
.slide { position: relative; display: flex; min-height: 100%; align-items: center; scroll-snap-align: start; padding: 5.5rem 2.75rem 3.5rem 1.25rem; }
.box { width: 100%; max-width: 65rem; margin-inline: auto; }
.cover { align-self: flex-end; padding-bottom: 4vh; }
.year { font-size: clamp(6rem, 22cqw, 15rem); font-weight: 700; line-height: .85; letter-spacing: -.05em; margin: 0 0 1.5rem -.04em; font-variant-numeric: lining-nums; }
.lead { font-size: 1.125rem; color: rgb(255 255 255 / .85); margin-bottom: .75rem; }
.big { font-size: clamp(4rem, 16cqw, 9rem); font-weight: 700; line-height: 1; letter-spacing: -.04em; font-variant-numeric: tabular-nums; color: #ffd796; }
.big small { color: #fff; font-size: max(1.125rem, .22em); font-weight: 500; letter-spacing: 0; margin-left: .75rem; }
.line { margin-top: 1.25rem; font-size: 1.125rem; line-height: 1.75; max-width: 34rem; text-wrap: pretty; }
.viz { margin-top: 2.5rem; }
.note { margin-top: 1rem; font-size: .8125rem; line-height: 1.6; color: rgb(255 255 255 / .72); }
.story { container-type: inline-size; }
/* The reward cards read the same colours as on an activity page (TopicCanvas). */
.gifts {
  --tone: oklch(from var(--accent-page) clamp(0.36, l, 0.5) c h);
  --tone-fill: oklch(from var(--accent-page) clamp(0.3, l, 0.5) c h);
  --track: color-mix(in oklab, var(--foreground) 14%, var(--card));
}
:global(.dark .gifts) {
  --tone: oklch(from var(--accent-page) clamp(0.78, l, 0.86) min(c, 0.13) h);
  --tone-fill: oklch(from var(--accent-page) clamp(0.42, l, 0.5) c h);
}
dt { font-size: .8125rem; color: rgb(255 255 255 / .72); }
dd { margin-top: .25rem; font-size: 1.5rem; font-weight: 600; font-variant-numeric: tabular-nums; }
.box > * { transition: opacity .7s, translate .7s cubic-bezier(.2, .7, .2, 1); }
.slide:not(.seen) .box > * { opacity: 0; translate: 0 1.75rem; }
.box > :nth-child(2) { transition-delay: .12s; }
.box > :nth-child(3) { transition-delay: .28s; }
.box > :nth-child(n + 4) { transition-delay: .42s; }
@media (prefers-reduced-motion: reduce) {
  .box > *, .art { transition: none; }
  .slide:not(.seen) .box > * { opacity: 1; translate: none; }
  .art { transform: none !important; }
}
</style>
