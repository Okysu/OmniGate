import { describe, expect, it } from 'vitest'
import { answerConfirm, askConfirm, confirmRequest } from './useConfirm'

describe('askConfirm', () => {
  it('resolves with the answer and closes', async () => {
    const yes = askConfirm({ title: 'a' })
    answerConfirm(true)
    expect(await yes).toBe(true)
    expect(confirmRequest.value).toBeNull()
  })
  it('counts a superseded question as declined', async () => {
    const first = askConfirm({ title: 'a' })
    const second = askConfirm({ title: 'b' })
    expect(await first).toBe(false)
    expect(confirmRequest.value?.title).toBe('b')
    answerConfirm(false)
    expect(await second).toBe(false)
  })
})
