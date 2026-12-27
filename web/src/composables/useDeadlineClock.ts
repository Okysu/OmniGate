import { computed, onScopeDispose, ref, watch } from 'vue'
import { useEventListener } from '@vueuse/core'

/** Keep the usual 30s display cadence, but don't leave an expired action or
 * forecast on screen until the next tick. One timer per view, not per row. */
export function useDeadlineClock(deadlines: () => number[]) {
  const times = computed(deadlines)
  const now = ref(Date.now())
  let timer: ReturnType<typeof setTimeout>
  function tick() {
    clearTimeout(timer)
    const time = Date.now()
    now.value = time
    let next = time + 30_000
    for (const deadline of times.value) {
      if (deadline > time && deadline < next) next = deadline
    }
    timer = setTimeout(tick, next - time)
  }
  watch(times, tick, { immediate: true })
  if (typeof document !== 'undefined')
    useEventListener(document, 'visibilitychange', tick)
  onScopeDispose(() => clearTimeout(timer))
  return now
}
