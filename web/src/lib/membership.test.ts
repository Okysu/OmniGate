import type { Membership, Source } from './membership'
import { expect, it } from 'vitest'
import { memberImport, validateImport } from './membership'

const config: Membership = {
  version: 4, enabled: false, started: '',
  levels: [{ name: '初始', threshold: 0, keep: 0, wallet: 100, draws: 0, rates: [] }],
}
const batch = { kind: 'plan', amount: ' 15.25 ', label: '', count: 3, included: false, id: 'plans' }
const sources: Source[] = [
  batch,
  { ...batch, id: 'old', included: true },
  { ...batch, id: 'gift' },
  { ...batch, id: 'topup', kind: 'wallet_credit', amount: '50' },
  { ...batch, id: 'entry', kind: 'manual' },
]
it('imports selected batches once at per-redemption value and references manual entries by ID', () => {
  const data = memberImport(config, sources, { plans: true, topup: true, old: true, entry: true, gift: false })
  expect(data.batches).toEqual({ plans: '15.25', topup: '50' })
  expect(data.manual).toEqual(['entry'])
  expect(validateImport(data)).toBe('')
})
it.each(['0', '', '0.0000000001', '-5', '12e3'])('rejects invalid paid amount %s', amount => {
  expect(validateImport(memberImport(config, [{...batch, amount}], { plans: true }))).toContain('plans')
})
it('rejects an invalid upgrade rate even on a different tab', () => {
  const extra = {name: '第二级', threshold: 10, keep: 0, wallet: 95, draws: 0, rates: [{group: 'GPT', new: 98, renew: 90, upgrade: 0}]}
  expect(validateImport(memberImport({...config, levels: [...config.levels, extra]}, [], {}))).toContain('Lv.1')
})
