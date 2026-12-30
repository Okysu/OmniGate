// Shared navigation of the public landing site (`/` and `/models`).
import type { RouteLocationRaw } from 'vue-router'

export interface LandingNavItem {
  key: string
  label: string
  to: RouteLocationRaw
}

/** Section anchors of the landing page (absolute, so they also work from `/models`). */
export const LANDING_SECTIONS: LandingNavItem[] = [
  { key: 'quickstart', label: '接入', to: { path: '/', hash: '#quickstart' } },
  { key: 'features', label: '特性', to: { path: '/', hash: '#features' } },
  { key: 'protocols', label: '接口', to: { path: '/', hash: '#protocols' } },
]

/** Public model plaza (phase5-api.md §3.3). */
export const PLAZA_NAV: LandingNavItem = { key: 'models', label: '模型与价格', to: '/models' }

export const LANDING_NAV: LandingNavItem[] = [...LANDING_SECTIONS, PLAZA_NAV]
