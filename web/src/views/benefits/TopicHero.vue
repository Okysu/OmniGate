<script setup lang="ts">
import type { Topic } from '@/lib/benefitPages'
import { computed } from 'vue'
import { countdownParts } from '@/lib/benefitPages'
import { formatBenefitDate } from '@/lib/benefits'
import { useSite } from '@/composables/useSite'
import TopicArt from './TopicArt.vue'

const props = defineProps<{
  page: Topic
  title: string
  summary: string
  badge: string
  now: number
  facts: { label: string, value: string }[]
  /** The reward sheet slides over the lower edge of the poster. */
  overlap?: boolean
}>()
const { siteName } = useSite()
const dates = computed(() =>
  [props.page.startsAt, props.page.endsAt]
    .map((t) => (t ? formatBenefitDate(t).split(' ')[0]?.replaceAll('/', '.') : ''))
    .filter(Boolean)
    .join(' — '),
)
const countdown = computed(() => props.page.layout === 'featured' && props.page.countdown ? countdownParts(props.page.endsAt, props.now) : [])
</script>

<template>
  <!-- The poster is a night of its own in both themes. -->
  <header class="hero dark text-white" :class="{ tall: page.layout === 'featured', overlap }">
    <TopicArt :banner="page.banner" :cover="page.cover" :color="page.color" :focus="page.focus" />
    <div class="scrim absolute inset-0" />
    <slot name="nav" />
    <div class="content relative">
      <p class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <span class="badge">{{ badge || siteName }}</span>
        <span v-if="dates" class="tabular-nums">{{ dates }}</span>
      </p>
      <h1>{{ title }}</h1>
      <p v-if="summary" class="summary whitespace-pre-line">
        {{ summary }}
      </p>
      <div v-if="countdown.length || facts.length || $slots.action" class="meta">
        <div v-if="countdown.length" role="timer" :aria-label="'距活动结束 ' + countdown.map(p => p.value + p.unit).join('')">
          <span class="label">距活动结束</span>
          <span class="clock" aria-hidden="true">
            <span v-for="part in countdown" :key="part.unit"><b>{{ part.value }}</b>{{ part.unit }}</span>
          </span>
        </div>
        <dl v-if="facts.length" class="facts">
          <div v-for="fact in facts" :key="fact.label">
            <dt class="label">
              {{ fact.label }}
            </dt>
            <dd>{{ fact.value }}</dd>
          </div>
        </dl>
      </div>
      <div v-if="$slots.action" class="mt-7">
        <slot name="action" />
      </div>
    </div>
  </header>
</template>

<style scoped>
.hero {
  position: relative;
  isolation: isolate;
  display: flex;
  min-width: 0;
  flex-direction: column;
  overflow: hidden;
}
.scrim {
  background: linear-gradient(to bottom, rgb(4 8 20 / 76%), rgb(4 8 20 / 62%) 60%, rgb(4 8 20 / 10%) 92%);
}
.content {
  display: flex;
  width: 100%;
  max-width: 1120px;
  flex: 1;
  flex-direction: column;
  align-items: flex-start;
  margin-inline: auto;
  padding: 36px 20px 150px;
}
.overlap .content {
  padding-bottom: 210px;
}
.badge {
  border: 1px solid rgb(255 255 255 / 45%);
  border-radius: 99px;
  background: rgb(255 255 255 / 12%);
  padding: 3px 12px;
}
h1 {
  margin-top: 20px;
  font-size: clamp(34px, 9cqi, 46px);
  font-weight: 700;
  line-height: 1.12;
  letter-spacing: -0.02em;
  text-wrap: balance;
}
.summary {
  max-width: 34em;
  margin-top: 14px;
  font-size: 16px;
  line-height: 1.75;
  text-wrap: pretty;
}
.meta {
  display: flex;
  flex-wrap: wrap;
  gap: 22px 44px;
  margin-top: 28px;
}
.label {
  display: block;
  color: rgb(255 255 255 / 78%);
  font-size: 13px;
}
.clock,
.facts {
  display: flex;
  gap: 16px;
  margin-top: 4px;
}
.facts {
  gap: 28px;
  margin-top: 0;
}
.clock span {
  font-size: 13px;
}
.clock b,
.facts dd {
  font-size: 28px;
  font-weight: 650;
  line-height: 1.25;
  font-variant-numeric: tabular-nums;
}
.clock b {
  margin-right: 4px;
}
.facts dd {
  margin-top: 4px;
}
@container (min-width: 760px) {
  .scrim {
    background:
      linear-gradient(to bottom, rgb(4 8 20 / 62%), transparent 104px),
      linear-gradient(to right, rgb(4 8 20 / 74%), rgb(4 8 20 / 42%) 42%, transparent 70%);
  }
  .content {
    justify-content: center;
    padding: 56px 40px;
  }
  .tall .content {
    min-height: 500px;
  }
  .overlap .content {
    padding-bottom: 136px;
  }
  h1 {
    max-width: 13em;
    font-size: clamp(46px, 5.4cqi, 72px);
  }
  .summary {
    font-size: 18px;
  }
  .clock b,
  .facts dd {
    font-size: 34px;
  }
}
</style>
