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
  countdownParts,
  pageFacts,
  presets,
  sampleCampaigns,
  scenes,
  tierFills,
  template,
  type Preset,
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
  it('每个模板都有画面、常用地址和可预览的示例奖励', () => {
    for (const [id, preset] of Object.entries(presets)) {
      const { page, slug } = template(id as Preset, [])
      expect(page.blocks.length).toBeGreaterThan(0)
      expect(page.color).toBe(scenes[preset.scene].color)
      if (id === 'blank') continue
      expect(slug).toMatch(/^[a-z0-9-]+$/)
      expect(page.banner).toBe(preset.scene)
      for (const b of page.blocks.filter(b => b.kind === 'campaigns')) {
        const items = sampleCampaigns(b)
        expect(items.length).toBeGreaterThan(0)
        expect(campaignTiers(items, items[0]!.startsAt).length).toBe(b.display === 'tiers' ? items.length : 0)
      }
    }
  })
  it('模板按触发条件关联活动', () => {
    const c = { ...emptyCampaign(), id: 'total', trigger: { kind: 'totalRecharge' as const, amount: '30', auto: true } }
    const first = { ...c, id: 'first', trigger: { kind: 'firstPurchase' as const, count: 1, auto: true } }
    expect(linked(template('recharge', [c, first]).page)).toEqual(['total'])
    expect(linked(template('spring', [c, first]).page)).toEqual(['total', 'first'])
    expect(linked(template('welcome', [c, { ...first, status: 'archived' }]).page)).toEqual([])
  })
  it('计算横幅数据、倒计时分段和各档进度', () => {
    const c = { ...emptyCampaign(), requirements: [], stock: 3, rewards: [{ type: 'balance' as const, amount: '12' }] }
    expect(pageFacts([c, { ...c, stock: 4 }]).map(f => f.value)).toEqual(['$12', '7', '2 项'])
    expect(pageFacts([c, { ...c, stock: -1 }]).map(f => f.label)).toEqual(['单份最高', '可领奖励'])
    expect(pageFacts([])).toEqual([])
    expect(countdownParts('2027-01-04T00:00:00Z', Date.parse('2027-01-02T22:58:57Z')).map(p => p.value)).toEqual(['01', '01', '01', '03'])
    expect(countdownParts(null, 0)).toEqual([])
    expect(tierFills([30, 50, 100], 60)).toEqual([100, 100, 20])
    expect(tierFills([30, 50], 15)).toEqual([50, 0])
    expect(tierFills([30], NaN)).toEqual([0])
  })
})
