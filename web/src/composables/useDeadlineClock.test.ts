import { afterEach, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import { useDeadlineClock } from './useDeadlineClock'

afterEach(() => vi.useRealTimers())

it('updates at each deadline, reschedules after a refresh, and disposes its one timer', async () => {
  vi.useFakeTimers()
  vi.setSystemTime(0)
  const deadlines = ref([NaN, 9000, 4000])
  const scope = effectScope()
  const now = scope.run(() => useDeadlineClock(() => deadlines.value))!
  try {
    expect(vi.getTimerCount()).toBe(1)
    vi.advanceTimersByTime(4000)
    expect(now.value).toBe(4000)
    vi.advanceTimersByTime(5000)
    expect(now.value).toBe(9000)
    deadlines.value = [8000, 10001]
    await nextTick()
    vi.advanceTimersByTime(1001)
    expect(now.value).toBe(10001)
    vi.advanceTimersByTime(30_000)
    expect(now.value).toBe(40001)
    expect(vi.getTimerCount()).toBe(1)
  }
  finally {
    scope.stop()
  }
  expect(vi.getTimerCount()).toBe(0)
})
