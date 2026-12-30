/// <reference types="vite/client" />
import { describe, expect, it } from 'vitest'
import { activeNavItem, NAV_GROUPS, visibleNav } from './nav'

const titles = (perms: string[]) => visibleNav(p => !p || perms.includes(p))

describe('console navigation', () => {
  it('gives members one area, with their own channels and plugins', () => {
    const groups = titles(['keys.own', 'stats.own', 'billing.own', 'channels.read', 'plugins.read'])
    expect(new Set(groups.map(g => g.area))).toEqual(new Set(['use']))
    expect(groups.find(g => g.label === '接入')?.items.slice(-2)).toMatchObject([{ title: '渠道' }, { title: '插件' }])
  })
  it('opens the admin area with any admin page', () => {
    const groups = titles(['channels.read', 'audit.read'])
    expect(groups.filter(g => g.area === 'admin').flatMap(g => g.items.map(i => i.title))).toEqual(['渠道', '审计日志'])
    expect(groups.find(g => g.label === '接入')?.items.map(i => i.title)).not.toContain('渠道')
  })
  it('matches the longest path', () => {
    expect(activeNavItem(NAV_GROUPS, '/console/billing/plans')).toMatchObject({ item: { title: '套餐' }, area: 'admin' })
    expect(activeNavItem(NAV_GROUPS, '/console/billing')?.item.title).toBe('钱包与订阅')
    expect(activeNavItem(NAV_GROUPS, '/console/channels/1')?.item.title).toBe('渠道')
    expect(activeNavItem(NAV_GROUPS, '/console/settings/profile')).toBeNull()
  })
})
