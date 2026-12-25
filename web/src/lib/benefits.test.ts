import { describe, expect, it, vi } from 'vitest'
import { rewardTitle, benefitsApi, benefitDateInput, benefitDateISO, formatBenefitDate, campaignState, emptyCampaign, newSparkTier, type PublicCampaign } from './benefits'
import { api } from './api'
import { buildPlanPayload, emptyPlanForm, formFromPlan, validatePlanForm } from './planForm'
import type { Plan } from './types'

describe('活动写入请求', () => {
  it('星火档位默认为草稿，保留自定义门槛、组合奖励，按预览版本补发', async () => {
    const tier = newSparkTier()
    expect(tier).toMatchObject({ status: 'draft', price: '0', perUserLimit: 1, conditions: { minPaidInvitees: 3 } })
    expect(emptyCampaign().conditions.minPaidInvitees).toBeUndefined()
    tier.conditions.minPaidInvitees = 5
    tier.rewards = [
      { type: 'balance', amount: '10' },
      { type: 'reset_card', kind: 'both', quantity: 2, validDays: 14, planIds: ['plus'] },
      { type: 'subscription', planId: 'gift' },
    ]
    const post = vi.spyOn(api, 'post').mockResolvedValue({})
    const get = vi.spyOn(api, 'get').mockResolvedValue({})
    try {
      await benefitsApi.save(tier)
      expect(post.mock.calls[0]?.[1]).toMatchObject({ conditions: { minPaidInvitees: 5 }, rewards: tier.rewards })
      await benefitsApi.sparkPreview('tier')
      expect(get).toHaveBeenCalledWith('/api/admin/benefits/campaigns/tier/spark')
      await benefitsApi.sparkBackfill('tier', 7, ['a', 'b'])
      expect(post).toHaveBeenLastCalledWith('/api/admin/benefits/campaigns/tier/spark', { version: 7, userIds: ['a', 'b'] })
    }
    finally { post.mockRestore(); get.mockRestore() }
  })

  it('新建时不发送空 UUID，编辑时只通过 URL 指定活动 ID', async () => {
    const c = { ...emptyCampaign(), title: '测试活动', stock: -1 }
    const post = vi.spyOn(api, 'post').mockResolvedValue(c)
    const put = vi.spyOn(api, 'put').mockResolvedValue(c)
    try {
      await benefitsApi.save(c)
      const created = post.mock.calls[0]!
      expect(created[0]).toBe('/api/admin/benefits/campaigns')
      expect(created[1]).not.toHaveProperty('id')
      expect(created[1]).toMatchObject({ title: '测试活动', rewards: [{ type: 'balance', amount: '1' }], stock: -1, perUserLimit: 1 })
      await benefitsApi.save({ ...c, id: 'activity-1', version: 3 })
      expect(put.mock.calls[0]![0]).toBe('/api/admin/benefits/campaigns/activity-1')
      expect(put.mock.calls[0]![1]).not.toHaveProperty('id')
      expect(put.mock.calls[0]![1]).toHaveProperty('version', 3)
    }
    finally { post.mockRestore(); put.mockRestore() }
  })
})

describe('活动中心', () => {
  it('传递触发条件，保留独立额度包和窗口回补', async () => {
    const c = emptyCampaign()
    c.trigger = { kind: 'renew', planIds: ['pro'], count: 1, auto: true, exclusive: 'spring' }
    c.rewards = [{ type: 'subscription', planId: 'gift' }, { type: 'restore', planIds: ['pro'], kind: 'weekly', quantity: 15 }]
    const post = vi.spyOn(api, 'post').mockResolvedValue({})
    try {
      await benefitsApi.save(c)
      expect(post.mock.calls[0]?.[1]).toMatchObject({ trigger: c.trigger, price: '0', rewards: c.rewards })
    }
    finally { post.mockRestore() }
    expect(rewardTitle({ type: 'badge', kind: '长明' })).toContain('长明')
    expect(rewardTitle({ type: 'extend', quantity: 3, targetName: 'Go' })).toContain('Go 延期 3 天')
    expect(rewardTitle(c.rewards[1]!)).toContain('15%')
  })
})

describe('福利活动状态', () => {
  const c: PublicCampaign = { ...emptyCampaign(), requirements: [] }
  const now = Date.parse('2026-11-11T00:00:00Z')
  it('时间边界、售罄和不限量', () => {
    expect(campaignState(c, now)).toBe('进行中')
    expect(campaignState({ ...c, startsAt: new Date(now + 1).toISOString() }, now)).toBe('未开始')
    expect(campaignState({ ...c, startsAt: new Date(now).toISOString() }, now)).toBe('进行中')
    expect(campaignState({ ...c, endsAt: new Date(now).toISOString() }, now)).toBe('已结束')
    expect(campaignState({ ...c, stock: 0 }, now)).toBe('已领完')
  })
  it('库存默认不限量，活动每人一次', () => {
    expect(emptyCampaign()).toMatchObject({ stock: -1, perUserLimit: 1, status: 'draft' })
  })
})

describe('套餐库存表单', () => {
  it('保留售罄和隐藏标记', () => {
    const f = emptyPlanForm()
    f.stock = 0
    f.hidden = true
    const payload = buildPlanPayload(f)
    expect(payload).toMatchObject({ stock: 0, hidden: true })
    expect(formFromPlan({ ...payload, id: 'p' } as Plan)).toMatchObject({ stock: 0, hidden: true })
  })
  it.each([-2, 0.5, '', 'a'])('拒绝非法库存 %s', (stock) => {
    const f = emptyPlanForm()
    f.stock = stock
    expect(validatePlanForm(f)).toHaveProperty('stock')
  })
})

describe('福利时间使用北京时间', () => {
  it('午夜活动边界固定为 UTC+8，不依赖浏览器时区', () => {
    expect(benefitDateInput('2026-11-13T16:00:00Z')).toBe('2026-11-14T00:00')
    expect(benefitDateISO('2026-11-14T00:00')).toBe('2026-11-13T16:00:00.000Z')
    expect(benefitDateISO('')).toBeNull()
    expect(formatBenefitDate('2026-11-13T16:00:00Z')).toMatch(/2026.*11.*14.*00:00/)
  })
})
