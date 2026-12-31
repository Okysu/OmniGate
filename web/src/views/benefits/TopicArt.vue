<script setup lang="ts">
/**
 * Poster artwork of an activity page. The subject sits at the bottom right, so
 * wide banners keep the left free for the title and phones keep the top free.
 */
import { computed, ref, useId, watch } from 'vue'

const props = defineProps<{ banner?: string, cover?: string, color: string, focus?: string }>()
const uid = useId()
const failed = ref(false)
watch(() => props.cover, () => (failed.value = false))
const image = computed(() => (props.cover && !failed.value ? props.cover : props.banner === 'winter' ? '/winter-banner.png' : ''))
const scene = computed(() => (props.banner && props.banner !== 'plain' ? props.banner : 'plain'))
const u = (name: string) => `url(#${uid}${name})`

// Deterministic scatter, so that a poster never changes between renders.
function scatter(count: number, seed: number) {
  let s = seed
  const next = () => (s = (s * 16807) % 2147483647) / 2147483647
  return Array.from({ length: count }, () => ({ a: next(), b: next(), c: next(), d: next() }))
}
function ridge(seed: number, base: number, height: number, step: number) {
  const points = scatter(Math.ceil(1600 / step) + 1, seed)
  const line = points.map((p, i) => `${i * step},${Math.round(base - height * (i % 2 ? 0.25 + p.a * 0.3 : 0.55 + p.b * 0.45))}`)
  return `M0,700 L${line.join(' L')} L1600,700 Z`
}
const stars = scatter(110, 77)
const trails = scatter(46, 4242).map((p, i) => {
  const r = 46 + i * 21
  const from = p.a * Math.PI * 2
  const to = from + 0.5 + p.b * 1.5
  const at = (t: number) => `${(1240 + r * Math.cos(t)).toFixed(1)},${(330 + r * Math.sin(t)).toFixed(1)}`
  return { d: `M${at(from)} A${r},${r} 0 0 1 ${at(to)}`, w: 0.8 + p.c * 1.8, o: 0.25 + p.d * 0.6, gold: p.c > 0.72 }
})
const coins = [3, 6, 9, 13, 18].map((n, i) => ({ x: 1010 + i * 128, n }))
const lanterns = [
  { x: 1130, y: 150, s: 0.8 },
  { x: 1310, y: 270, s: 1.25 },
  { x: 1490, y: 120, s: 1 },
]
const confetti = scatter(44, 909)
</script>

<template>
  <div class="absolute inset-0 overflow-hidden" :style="{ backgroundColor: color }" aria-hidden="true">
    <img
      v-if="image"
      :src="image"
      alt=""
      referrerpolicy="no-referrer"
      class="size-full object-cover"
      :style="{ objectPosition: focus || (cover ? 'center' : '78% center') }"
      @error="failed = true"
    >
    <svg v-else viewBox="0 0 1600 700" preserveAspectRatio="xMaxYMax slice" class="size-full">
      <template v-if="scene === 'dawn'">
        <defs>
          <linearGradient :id="uid + 'sky'" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stop-color="#123c5a" /><stop offset=".42" stop-color="#3f7f93" /><stop offset=".7" stop-color="#f0b27e" /><stop offset="1" stop-color="#f7d9a8" />
          </linearGradient>
          <linearGradient :id="uid + 'river'" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stop-color="#ffe3b0" /><stop offset="1" stop-color="#e98f5a" />
          </linearGradient>
          <radialGradient :id="uid + 'glow'"><stop offset="0" stop-color="#fff3d2" /><stop offset=".3" stop-color="#ffdca0" stop-opacity=".65" /><stop offset="1" stop-color="#ffdca0" stop-opacity="0" /></radialGradient>
        </defs>
        <rect width="1600" height="700" :fill="u('sky')" />
        <circle cx="1270" cy="410" r="340" :fill="u('glow')" />
        <circle cx="1270" cy="410" r="86" fill="#fff6de" />
        <path :d="ridge(31, 520, 190, 92)" fill="#8fa9a6" />
        <path :d="ridge(57, 570, 180, 118)" fill="#5b8489" />
        <path :d="ridge(83, 625, 170, 146)" fill="#2f6070" />
        <path d="M1268,560 C1330,585 1190,606 1262,634 C1330,660 1130,676 1080,700 L1500,700 C1470,668 1400,650 1392,628 C1384,600 1310,584 1276,560 Z" :fill="u('river')" />
        <path d="M0,700 L0,596 C170,560 330,640 520,622 C720,604 860,676 1090,700 Z" fill="#173f52" />
        <path d="M1600,700 L1600,560 C1540,566 1490,600 1470,632 C1452,662 1480,684 1500,700 Z" fill="#173f52" />
        <path d="M1050,250 q16,-14 30,0 q14,-14 30,0 M1118,214 q12,-10 22,0 q10,-10 22,0 M1010,206 q10,-9 19,0 q9,-9 19,0" fill="none" stroke="#173f52" stroke-width="4" stroke-linecap="round" />
      </template>

      <template v-else-if="scene === 'spring'">
        <defs>
          <linearGradient :id="uid + 'sky'" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#7d0d1d" /><stop offset="1" stop-color="#c02530" /></linearGradient>
          <linearGradient :id="uid + 'moon'" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ffe6a8" /><stop offset="1" stop-color="#f1b35a" /></linearGradient>
          <linearGradient :id="uid + 'lamp'" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#a90f1f" /><stop offset=".42" stop-color="#ff5a3c" /><stop offset="1" stop-color="#8d0b1b" /></linearGradient>
        </defs>
        <rect width="1600" height="700" :fill="u('sky')" />
        <circle cx="1310" cy="350" r="250" :fill="u('moon')" />
        <circle cx="1310" cy="350" r="276" fill="none" stroke="#f1b35a" stroke-opacity=".5" stroke-width="2" />
        <g fill="none" stroke="#4a0a12" stroke-linecap="round">
          <path d="M1600,520 C1500,500 1440,440 1370,450 C1290,462 1240,430 1170,452" stroke-width="13" />
          <path d="M1430,466 C1410,420 1420,390 1396,360 M1290,452 C1270,420 1250,410 1236,378 M1500,494 C1500,450 1530,430 1530,396" stroke-width="7" />
        </g>
        <g v-for="(p, i) in [[1396,356,1],[1236,374,1.1],[1170,452,.9],[1530,392,1],[1340,452,1.2],[1452,470,.95],[1274,430,.8]]" :key="i" :transform="`translate(${p[0]} ${p[1]}) scale(${p[2]}) rotate(${i * 25})`">
          <circle v-for="k in 5" :key="k" :cx="15 * Math.cos(k * 1.2566)" :cy="15 * Math.sin(k * 1.2566)" r="12" fill="#ffd9d2" />
          <circle r="7" fill="#d5303a" /><circle r="3" fill="#ffe08a" />
        </g>
        <g v-for="l in lanterns" :key="l.x" :transform="`translate(${l.x} ${l.y}) scale(${l.s})`">
          <path d="M0,-600 V-58" stroke="#f1c46c" stroke-width="2.5" />
          <rect x="-24" y="-60" width="48" height="13" rx="3" fill="#f1c46c" />
          <ellipse rx="70" ry="50" :fill="u('lamp')" />
          <path d="M-36,-43 Q-60,0 -36,43 M-13,-49 Q-22,0 -13,49 M13,-49 Q22,0 13,49 M36,-43 Q60,0 36,43" fill="none" stroke="#ffc46b" stroke-opacity=".6" stroke-width="2" />
          <rect x="-24" y="47" width="48" height="13" rx="3" fill="#f1c46c" />
          <path d="M0,60 V84 M-7,84 V132 M0,84 V140 M7,84 V132" stroke="#f1c46c" stroke-width="3" /><circle cy="82" r="7" fill="#f1c46c" />
        </g>
        <g v-for="(c, i) in [[900,690,1.1],[1180,720,1.5],[1500,700,1.35],[620,730,1.2]]" :key="'c' + i" :transform="`translate(${c[0]} ${c[1]}) scale(${c[2]})`" fill="none" stroke="#f1c46c" stroke-width="3">
          <path v-for="(q, k) in [[-86,10],[0,-22],[86,10]]" :key="k" :d="[56, 40, 24].map((r) => `M${q[0]! - r},${q[1]! + 30} a${r},${r} 0 0 1 ${2 * r},0`).join(' ')" :fill="i % 2 ? '#a4182a' : '#8b1224'" />
        </g>
      </template>

      <template v-else-if="scene === 'stars'">
        <defs>
          <linearGradient :id="uid + 'sky'" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#0c1238" /><stop offset=".6" stop-color="#2b2f78" /><stop offset="1" stop-color="#a5628f" /></linearGradient>
          <radialGradient :id="uid + 'fire'"><stop offset="0" stop-color="#ffcf7a" stop-opacity=".95" /><stop offset=".35" stop-color="#ff9a4d" stop-opacity=".45" /><stop offset="1" stop-color="#ff9a4d" stop-opacity="0" /></radialGradient>
        </defs>
        <rect width="1600" height="700" :fill="u('sky')" />
        <circle v-for="(s, i) in stars" :key="i" :cx="s.a * 1600" :cy="s.b * 520" :r="0.6 + s.c * 1.5" fill="#fff" :opacity="0.25 + s.d * 0.6" />
        <path v-for="(t, i) in trails" :key="'t' + i" :d="t.d" fill="none" :stroke="t.gold ? '#ffd796' : '#cfd6ff'" :stroke-width="t.w" :opacity="t.o" stroke-linecap="round" />
        <circle cx="1240" cy="330" r="5" fill="#fff" />
        <path :d="ridge(19, 640, 110, 130)" fill="#3a2f63" />
        <path d="M0,700 V640 C300,590 560,668 860,640 C1060,622 1180,560 1330,566 C1450,570 1530,600 1600,590 V700 Z" fill="#15153a" />
        <circle cx="1350" cy="556" r="130" :fill="u('fire')" />
        <path d="M1398,568 L1440,506 L1494,574 Z" fill="#ff9e58" /><path d="M1440,506 L1494,574 L1456,571 Z" fill="#b85a4a" /><path d="M1428,569 L1440,532 L1453,571 Z" fill="#ffe3a6" />
        <path d="M1337,566 q-12,-20 6,-38 q0,14 9,16 q2,-14 -2,-26 q24,20 16,48 z" fill="#ffd98a" />
        <path d="M1328,568 l46,-8 M1330,559 l44,10" stroke="#5d3440" stroke-width="7" stroke-linecap="round" />
        <g fill="#0c0c28"><circle cx="1284" cy="524" r="9" /><path d="M1270,568 q-2,-34 14,-35 q17,2 18,24 l12,8 v5 z" /></g>
      </template>

      <template v-else-if="scene === 'steps'">
        <defs>
          <linearGradient :id="uid + 'sky'" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#05302f" /><stop offset="1" stop-color="#0d6a5b" /></linearGradient>
          <linearGradient :id="uid + 'rim'" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#ffdf8c" /><stop offset=".35" stop-color="#f6b93f" /><stop offset="1" stop-color="#a8661a" /></linearGradient>
          <linearGradient :id="uid + 'top'" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#fff0bd" /><stop offset="1" stop-color="#f2b941" /></linearGradient>
          <radialGradient :id="uid + 'glow'"><stop offset="0" stop-color="#ffe9a8" stop-opacity=".5" /><stop offset="1" stop-color="#ffe9a8" stop-opacity="0" /></radialGradient>
        </defs>
        <rect width="1600" height="700" :fill="u('sky')" />
        <path v-for="k in 6" :key="k" :d="`M${700 + k * 150},700 L${1130 + k * 150},0 h58 L${800 + k * 150},700 Z`" fill="#fff" :opacity="0.015 + k * 0.006" />
        <circle cx="1500" cy="250" r="330" :fill="u('glow')" />
        <path d="M760,700 C980,630 1300,612 1600,626 V700 Z" fill="#042524" />
        <g v-for="s in coins" :key="s.x">
          <ellipse :cx="s.x + 16" cy="662" rx="74" ry="17" fill="#021715" opacity=".55" />
          <g v-for="n in s.n" :key="n" :transform="`translate(${s.x + (n * 7 % 5) - 2} ${660 - n * 23})`">
            <path d="M-56,0 v19 a56,17 0 0 0 112,0 v-19 z" :fill="u('rim')" />
            <path d="M-38,14 v18 M-20,18 v18 M0,19 v18 M20,18 v18 M38,14 v18" stroke="#8a5315" stroke-opacity=".45" stroke-width="2" />
            <ellipse rx="56" ry="17" :fill="u('top')" />
          </g>
          <ellipse :cx="s.x + (s.n * 7 % 5) - 2" :cy="660 - s.n * 23" rx="40" ry="11" fill="none" stroke="#c98a25" stroke-width="2.5" />
          <path :transform="`translate(${s.x + (s.n * 7 % 5) - 2} ${660 - s.n * 23})`" d="M0,-6 L14,0 L0,6 L-14,0 Z" fill="#c98a25" />
        </g>
      </template>

      <template v-else-if="scene === 'gift'">
        <defs>
          <linearGradient :id="uid + 'sky'" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1b3fbf" /><stop offset="1" stop-color="#5b8df5" /></linearGradient>
          <linearGradient :id="uid + 'a'" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ffffff" /><stop offset="1" stop-color="#dbe6ff" /></linearGradient>
          <linearGradient :id="uid + 'b'" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#c3d4fb" /><stop offset="1" stop-color="#93afec" /></linearGradient>
          <linearGradient :id="uid + 'r'" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#ff8a70" /><stop offset="1" stop-color="#e8443c" /></linearGradient>
        </defs>
        <rect width="1600" height="700" :fill="u('sky')" />
        <circle cx="1310" cy="430" r="330" fill="#fff" opacity=".07" /><circle cx="1310" cy="430" r="220" fill="#fff" opacity=".08" />
        <g v-for="(c, i) in confetti" :key="i" :transform="`translate(${820 + c.a * 780} ${c.b * 480}) rotate(${c.c * 180})`">
          <rect v-if="i % 3" :width="8 + c.d * 10" height="6" rx="1" :fill="['#ffd15c', '#ff8a70', '#ffffff'][i % 3]" :opacity=".5 + c.d / 2" />
          <circle v-else :r="3 + c.d * 4" fill="#ffd15c" />
        </g>
        <path d="M640,700 C900,628 1240,616 1600,640 V700 Z" fill="#17359f" />
        <ellipse cx="1330" cy="650" rx="230" ry="30" fill="#0f2675" opacity=".6" />
        <path d="M1150,420 L1310,458 V662 L1150,618 Z" :fill="u('a')" /><path d="M1310,458 L1480,414 V612 L1310,662 Z" :fill="u('b')" />
        <path d="M1212,434 l42,10 V647 l-42,-11 Z" :fill="u('r')" /><path d="M1376,441 l42,-11 V630 l-42,13 Z" fill="#c9332f" />
        <path d="M1132,372 L1310,414 V464 L1132,420 Z" fill="#fff" /><path d="M1310,414 L1500,364 V414 L1310,464 Z" fill="#b3c8f8" />
        <path d="M1132,372 L1316,330 L1500,364 L1310,414 Z" fill="#eef4ff" />
        <path d="M1208,390 l46,11 V450 l-46,-11 Z" :fill="u('r')" /><path d="M1374,397 l46,-12 V435 l-46,12 Z" fill="#c9332f" />
        <path d="M1208,390 L1396,345 L1440,353 L1254,401 Z" fill="#ff7a63" /><path d="M1200,356 L1246,346 L1420,385 L1374,397 Z" fill="#ff8f78" />
        <path d="M1316,366 C1250,372 1180,330 1206,282 C1232,240 1304,300 1316,366 Z" :fill="u('r')" /><path d="M1316,366 C1390,366 1450,312 1420,270 C1388,232 1322,296 1316,366 Z" :fill="u('r')" />
        <path d="M1310,358 C1268,352 1224,326 1230,300 C1244,284 1294,318 1310,358 Z M1322,356 C1366,346 1404,310 1394,290 C1376,278 1330,314 1322,356 Z" fill="#b92a2b" />
        <ellipse cx="1316" cy="366" rx="25" ry="18" fill="#ff9a84" />
      </template>

      <template v-else>
        <defs>
          <radialGradient :id="uid + 'glow'" cx=".8" cy=".5" r=".8"><stop offset="0" stop-color="#fff" stop-opacity=".34" /><stop offset=".5" stop-color="#fff" stop-opacity=".08" /><stop offset="1" stop-color="#000" stop-opacity=".25" /></radialGradient>
          <linearGradient :id="uid + 'ring'" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".55" /><stop offset="1" stop-color="#fff" stop-opacity=".03" /></linearGradient>
        </defs>
        <rect width="1600" height="700" :fill="u('glow')" />
        <g fill="none" :stroke="u('ring')"><circle v-for="k in 7" :key="k" cx="1330" cy="400" :r="k * 74" :stroke-width="k === 3 ? 26 : 1.5" /></g>
        <circle cx="1330" cy="400" r="58" fill="#fff" opacity=".9" /><circle cx="1487" cy="245" r="17" fill="#fff" /><circle cx="1036" cy="445" r="10" fill="#fff" opacity=".8" />
      </template>
    </svg>
  </div>
</template>
