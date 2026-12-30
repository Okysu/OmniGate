<script setup lang="ts">
import { computed } from 'vue'

/**
 * The picture of the landing page: a monumental gate of nested arches. The names of the
 * callable models are set along the arches; the doorway in the middle is left free for the
 * caller's content. Decorative, the same facts are in the text of the page.
 */
const props = defineProps<{ names: string[] }>()

const CX = 800
const SPRING = 800
const BASE = 960

function arch(r: number) {
  return `M${CX - r} ${BASE}V${SPRING}A${r} ${r} 0 0 1 ${CX + r} ${SPRING}V${BASE}`
}

/** Outside in; each arch covers the middle of the one before it. */
const ARCHES = [1120, 900, 710, 545, 405, 300, 212]
const DOOR = 138

const RINGS = [
  { r: 340, size: 30 },
  { r: 245, size: 25 },
  { r: 166, size: 20 },
]
const rings = computed(() => RINGS.map((ring, i) => {
  const list = props.names.map((_, n) => props.names[(n + i * 2) % props.names.length]!)
  const once = `${list.join('   ·   ')}   ·   `
  // Enough copies to run past both feet of the arch.
  const length = Math.PI * ring.r + 2 * (BASE - SPRING)
  const copies = Math.ceil(length / (once.length * ring.size * 0.42)) + 1
  return { ...ring, id: `gate-ring-${i}`, text: once.repeat(Math.min(copies, 24)) }
}))
</script>

<template>
  <svg class="gate" viewBox="0 0 1600 900" preserveAspectRatio="xMidYMax slice" aria-hidden="true" focusable="false">
    <defs>
      <radialGradient id="gate-door" gradientUnits="userSpaceOnUse" :cx="CX" cy="900" r="260">
        <stop offset="0" stop-color="var(--gate-light)" />
        <stop offset="1" stop-color="var(--gate-light-far)" />
      </radialGradient>
      <path v-for="r in rings" :id="r.id" :key="r.id" :d="arch(r.r)" />
    </defs>
    <g v-for="(r, i) in ARCHES" :key="r" class="gate-arch" :style="{ '--i': ARCHES.length - i }">
      <path :d="arch(r)" :style="{ fill: `color-mix(in oklch, var(--gate-near) ${Math.round(((i + 1) / ARCHES.length) ** 1.5 * 100)}%, var(--gate-far))` }" />
      <path :d="arch(r - 1.5)" class="gate-edge" :style="{ strokeOpacity: 0.1 + i * 0.07 }" />
    </g>
    <path :d="arch(DOOR)" fill="url(#gate-door)" />
    <g class="gate-names">
      <text v-for="(r, i) in rings" :key="r.id" :font-size="r.size" :fill-opacity="0.62 + i * 0.14" dominant-baseline="central" xml:space="preserve"><textPath :href="`#${r.id}`">{{ r.text }}</textPath></text>
    </g>
  </svg>
</template>

<style scoped>
.gate-edge {
  fill: none;
  stroke: white;
  stroke-width: 2;
}
.gate-names {
  fill: white;
  font-weight: 600;
}
@media (prefers-reduced-motion: no-preference) {
  .gate-arch {
    transform-origin: 50% 100%;
    transform-box: view-box;
    animation: gate-rise 900ms cubic-bezier(0.16, 1, 0.3, 1) calc(var(--i) * 60ms) backwards;
  }
  .gate-names {
    animation: gate-names 700ms ease-out 700ms backwards;
  }
}
@keyframes gate-rise {
  from {
    transform: scale(0.86);
    opacity: 0;
  }
}
@keyframes gate-names {
  from {
    opacity: 0;
  }
}
</style>
