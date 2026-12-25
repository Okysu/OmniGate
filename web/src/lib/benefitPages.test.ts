import { describe, expect, it } from 'vitest'
import { emptyCampaign } from './benefits'
import {
  campaignTiers,
  tierProgress,
  cells,
  formatCountdown,
  interpolate,
  levels,
  linked,
  template,
} from './benefitPages'

describe('专题页面', () => {
  it('按门槛排序并插值，起点不同或重复时不合并', () => {
    const start = '2027-01-01T00:00:00Z'
    const c = { ...emptyCampaign(), requirements: [], startsAt: start, rechargeThreshold: '100' }
    const low = { ...c, rechargeThreshold: '50' }
    expect(campaignTiers([c, low], start).map((t) => t.threshold)).toEqual([50, 100])
    const history = { ...low, includeHistory: true }
    expect(campaignTiers([history], null)).toHaveLength(1)
    expect(campaignTiers([history, c], start)).toEqual([])
    expect(campaignTiers([c, c], start)).toEqual([])
    expect(campaignTiers([c], '2027-01-02T00:00:00Z')).toEqual([])
    expect(campaignTiers([{ ...c, minPaidInvitees: 3 }], null)[0]?.invite).toBe(true)
    expect(tierProgress([30, 50, 100, 200], 70).percent).toBeCloseTo(46.667, 2)
    expect(tierProgress([30], 30)).toEqual({ next: -1, percent: 100 })
    expect(tierProgress([30], NaN)).toEqual({ next: -1, percent: 0 })
  })
  it('倒计时只显示扣除整天后的小时数，到期前不提前结束', () => {
    const end = '2027-01-04T00:00:00+08:00'
    const remaining = (seconds: number) => formatCountdown(end, Date.parse(end) - seconds * 1000)
    expect(remaining(229 * 3600 + 22 * 60 + 6)).toBe('9 天 13:22:06')
    expect(remaining(86400)).toBe('1 天 00:00:00')
    expect(remaining(86399)).toBe('23:59:59')
    expect(remaining(0.1)).toBe('00:00:01')
    expect(remaining(0)).toBe('已结束')
    expect(remaining(-1)).toBe('已结束')
    expect(formatCountdown(null, 0)).toBe('长期有效')
  })
  it('只替换已定义变量，不递归解析用户输入', () => {
    expect(
      interpolate('{{user.name}} {{constructor}} {{missing}} {{zero}}', {
        'user.name': '{{user.balance}}',
        zero: 0,
      }),
    ).toBe('{{user.balance}} — — 0')
    expect(cells('姓名|人数\n\n访客 | 0')).toEqual([
      ['姓名', '人数'],
      ['访客', '0'],
    ])
    expect(levels('100,30，30 0 -2 foo 50')).toEqual([30, 50, 100])
  })
  it('模板按活动分组，排除归档活动，重复引用只计一次', () => {
    const c = { ...emptyCampaign(), title: '圣诞补给 · Go', id: 'go' }
    const { page } = template('year', [c, { ...c, status: 'archived', id: 'old' }])
    expect(page.layout).toBe('featured')
    expect(page.blocks.filter(b => b.defaultTab).map(b => b.title)).toEqual(['跨年蓄势'])
    expect(page.countdown).toBe(true)
    expect(template('blank', []).page.layout).toBeUndefined()
    page.blocks.push(...page.blocks)
    expect(linked(page)).toEqual(['go'])
    expect(linked(template('spark', [c]).page)).toEqual([])
  })
})
