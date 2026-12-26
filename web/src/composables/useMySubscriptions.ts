import type { Subscription } from '@/lib/types'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useEventListener, useIntervalFn } from '@vueuse/core'
import { billingApi } from '@/lib/endpoints'
import { sortSubscriptions } from '@/lib/quota'

/** One owner-scoped read for every card. A stale poll must never undo an
 * explicit refresh after redeeming, reordering, finishing or resetting. */
export function useMySubscriptions(enabled: () => boolean = () => true) {
  const subscriptions = ref<Subscription[] | null>(null)
  const subsLoading = ref(false)
  const subsError = ref<unknown>(null)
  let request: AbortController | undefined
  let lastRead = 0
  async function read(quiet: boolean) {
    if (!enabled())
      return
    request?.abort()
    const controller = new AbortController()
    request = controller
    if (!quiet) {
      subsLoading.value = true
      subsError.value = null
    }
    try {
      const result = await billingApi.subscriptions(controller.signal)
      if (!controller.signal.aborted) {
        subscriptions.value = sortSubscriptions(result.items)
        subsError.value = null
        lastRead = Date.now()
      }
    }
    catch (err) {
      if (!quiet && !controller.signal.aborted)
        subsError.value = err
    }
    finally {
      if (controller === request) {
        request = undefined
        subsLoading.value = false
      }
    }
  }
  const loadSubscriptions = () => read(false)
  function refreshVisible() {
    if (!request && !document.hidden && Date.now() - lastRead >= 60_000 && subscriptions.value?.some(s => s.status === 'active'))
      void read(true)
  }
  onMounted(loadSubscriptions)
  useIntervalFn(refreshVisible, 120_000)
  useEventListener(document, 'visibilitychange', refreshVisible)
  onBeforeUnmount(() => request?.abort())
  return { subscriptions, subsLoading, subsError, loadSubscriptions }
}
