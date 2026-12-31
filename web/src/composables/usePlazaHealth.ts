import type { PlazaHealth, PlazaModelHealth } from '@/lib/types'
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core'
import { computed, onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import { plazaApi } from '@/lib/endpoints'

/** The server refreshes its statistics once a minute. */
const POLL_MS = 60_000

/**
 * Recent model health for the plaza cards: loaded on mount, then every minute while the tab
 * is visible. It only decorates the catalog, so a failure keeps the last data and says nothing.
 */
export function usePlazaHealth() {
  const health = shallowRef<PlazaHealth | null>(null)
  const visibility = useDocumentVisibility()
  let controller: AbortController | null = null

  async function load() {
    controller?.abort()
    const ctrl = new AbortController()
    controller = ctrl
    try {
      const res = await plazaApi.health(ctrl.signal)
      if (controller === ctrl)
        health.value = res
    }
    catch {
      // Older backend, network error or aborted: the cards simply show no health.
    }
  }

  const { pause, resume } = useIntervalFn(load, POLL_MS, { immediate: false })
  watch(visibility, (v) => {
    if (v === 'visible') {
      void load()
      resume()
    }
    else {
      pause()
    }
  })
  onMounted(() => {
    void load()
    if (visibility.value === 'visible')
      resume()
  })
  onBeforeUnmount(() => controller?.abort())

  const byModel = computed(() => new Map<string, PlazaModelHealth>((health.value?.items ?? []).map(m => [m.model, m])))
  return { health, byModel, load }
}
