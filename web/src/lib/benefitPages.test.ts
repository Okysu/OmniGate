import { describe, expect, it } from 'vitest'
import { emptyCampaign } from './benefits'
import { cells, interpolate, levels, linked, template } from './benefitPages'

describe('专题页面', () => {
  it('只替换已定义变量，不递归解析用户输入', () => {
    expect(interpolate('{{user.name}} {{constructor}} {{missing}} {{zero}}', { 'user.name': '{{user.balance}}', zero: 0 })).toBe('{{user.balance}} — — 0')
    expect(cells('姓名|人数\n\n访客 | 0')).toEqual([['姓名', '人数'], ['访客', '0']])
    expect(levels('100,30，30 0 -2 foo 50')).toEqual([30, 50, 100])
  })
  it('模板按活动分组，排除归档活动，重复引用只计一次', () => {
    const c = { ...emptyCampaign(), title: '圣诞补给 · Go', id: 'go' }
    const { page } = template('year', [c, { ...c, status: 'archived', id: 'old' }])
    page.blocks.push(...page.blocks)
    expect(linked(page)).toEqual(['go'])
    expect(linked(template('spark', [c]).page)).toEqual([])
  })
})
