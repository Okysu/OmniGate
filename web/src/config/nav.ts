import type { Component } from 'vue'
import {
  BarChart3,
  Bell,
  Blocks,
  Boxes,
  Cable,
  CalendarClock,
  FileClock,
  Gift,
  Orbit,
  Award,
  GitFork,
  KeyRound,
  LayoutDashboard,
  Network,
  Package,
  RotateCcw,
  Route as RouteIcon,
  ScrollText,
  Settings,
  ShoppingCart,
  ShieldCheck,
  Store,
  Tags,
  Ticket,
  UserPlus,
  Users,
  UsersRound,
  Wallet,
} from '@lucide/vue'
import { CONSOLE_BASE } from '@/lib/paths'

export interface PlaceholderInfo {
  /** Roadmap phase in which the page is planned, e.g. "Phase 1". */
  phase: string
  /** What the page will contain once implemented. */
  description: string
  /** Optional bullet list of planned capabilities. */
  features?: string[]
}

export interface NavItem {
  title: string
  /** Absolute path under `/console` (see `lib/paths.ts`). */
  to: string
  icon: Component
  /**
   * Permission required to see the entry. Purely cosmetic: the backend enforces
   * authorization on every API call. Strings must match what `/api/me` returns.
   */
  permission?: string
  /** Present when the page is not implemented yet. */
  placeholder?: PlaceholderInfo
  /** Live counter rendered next to the entry (`unread`: unread notifications, polled). */
  badge?: 'unread'
}

/** The sidebar shows one area at a time: what I use, or what I run for others. */
export type NavArea = 'use' | 'admin'

export const NAV_AREA_LABELS: Record<NavArea, string> = { use: '使用', admin: '管理' }

export interface NavGroup {
  label: string | null
  area: NavArea
  items: NavItem[]
}

const CHANNELS: NavItem = { title: '渠道', to: '/console/channels', icon: Cable, permission: 'channels.read' }
const PLUGINS: NavItem = { title: '插件', to: '/console/plugins', icon: Blocks, permission: 'plugins.read' }

export const NAV_GROUPS: NavGroup[] = [
  {
    label: null,
    area: 'use',
    items: [
      { title: '概览', to: '/console', icon: LayoutDashboard },
      // Every signed-in user; the badge shows the unread count (no header bell by design).
      { title: '通知中心', to: '/console/notifications', icon: Bell, badge: 'unread' },
    ],
  },
  {
    label: '接入',
    area: 'use',
    items: [
      { title: 'API Keys', to: '/console/keys', icon: KeyRound, permission: 'keys.own' },
      { title: '模型广场', to: '/console/plaza', icon: Store },
      { title: '我的模型', to: '/console/my-models', icon: Boxes },
      { title: '模型路由', to: '/console/model-routes', icon: GitFork, permission: 'keys.own' },
    ],
  },
  {
    label: '用量',
    area: 'use',
    items: [
      { title: '请求日志', to: '/console/logs', icon: ScrollText, permission: 'stats.own' },
      { title: '统计', to: '/console/stats', icon: BarChart3, permission: 'stats.own' },
    ],
  },
  {
    label: '账户',
    area: 'use',
    items: [
      { title: '钱包与订阅', to: '/console/billing', icon: Wallet, permission: 'billing.own' },
      { title: '购买套餐', to: '/console/store', icon: ShoppingCart, permission: 'billing.own' },
      { title: '活动中心', to: '/console/benefits', icon: Gift, permission: 'billing.own' },
      { title: '成长中心', to: '/console/membership', icon: Orbit, permission: 'billing.own' },
      { title: '邀请返利', to: '/console/referral', icon: UserPlus, permission: 'billing.own' },
    ],
  },
  {
    label: '网关',
    area: 'admin',
    items: [
      CHANNELS,
      { title: '路由', to: '/console/routes', icon: RouteIcon, permission: 'routes.manage' },
      { title: '模型管理', to: '/console/models', icon: Tags, permission: 'models.manage' },
      PLUGINS,
      { title: '边缘节点', to: '/console/admin/edges', icon: Network, permission: 'settings.write' },
    ],
  },
  {
    label: '商业',
    area: 'admin',
    items: [
      { title: '套餐', to: '/console/billing/plans', icon: Package, permission: 'billing.manage' },
      { title: '订阅管理', to: '/console/billing/subscriptions', icon: CalendarClock, permission: 'billing.manage' },
      { title: '兑换码', to: '/console/billing/redeem-codes', icon: Ticket, permission: 'billing.manage' },
      { title: '重置卡', to: '/console/billing/reset-cards', icon: RotateCcw, permission: 'billing.manage' },
      { title: '成长体系', to: '/console/admin/membership', icon: Award, permission: 'billing.manage' },
    ],
  },
  {
    label: '用户与安全',
    area: 'admin',
    items: [
      { title: '用户', to: '/console/admin/users', icon: Users, permission: 'users.read' },
      { title: '用户组', to: '/console/admin/groups', icon: UsersRound, permission: 'users.read' },
      { title: '管控系统', to: '/console/admin/control', icon: ShieldCheck, permission: 'settings.write' },
      { title: '审计日志', to: '/console/admin/audit', icon: FileClock, permission: 'audit.read' },
    ],
  },
  {
    label: '系统',
    area: 'admin',
    items: [
      { title: '系统设置', to: '/console/admin/settings', icon: Settings, permission: 'settings.write' },
    ],
  },
]

export const NAV_ITEMS: NavItem[] = NAV_GROUPS.flatMap(g => g.items)

/**
 * The groups a user can see. Channels and plugins are open to everyone who may bring
 * their own, so on their own they do not make an admin area: users without any admin
 * page get them under 接入, next to their keys, and never see the switch.
 */
export function visibleNav(can: (permission?: string) => boolean): NavGroup[] {
  const groups = NAV_GROUPS
    .map(g => ({ ...g, items: g.items.filter(i => can(i.permission)) }))
    .filter(g => g.items.length > 0)
  const shared = [CHANNELS, PLUGINS]
  const isAdmin = groups.some(g => g.area === 'admin' && g.items.some(i => !shared.includes(i)))
  if (isAdmin)
    return groups
  const own = shared.filter(i => can(i.permission))
  const use = groups.filter(g => g.area === 'use')
  if (!own.length)
    return use
  return use.some(g => g.label === '接入')
    ? use.map(g => g.label === '接入' ? { ...g, items: [...g.items, ...own] } : g)
    : [...use, { label: '接入', area: 'use', items: own }]
}

/** The entry a path belongs to: longest prefix, so /billing/plans is not /billing. */
export function activeNavItem(groups: NavGroup[], path: string): { item: NavItem, area: NavArea } | null {
  let best: { item: NavItem, area: NavArea } | null = null
  for (const g of groups) {
    for (const item of g.items) {
      const hit = item.to === CONSOLE_BASE ? path === CONSOLE_BASE : path === item.to || path.startsWith(`${item.to}/`)
      if (hit && (!best || item.to.length > best.item.to.length))
        best = { item, area: g.area }
    }
  }
  return best
}

/**
 * Build-time documentation link (VITE_DOCS_URL). The runtime `site.docsUrl` setting
 * takes precedence — use `useSite().docsUrl` instead of reading this directly.
 */
export const DOCS_URL: string | null = import.meta.env.VITE_DOCS_URL || null
