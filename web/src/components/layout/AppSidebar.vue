<script setup lang="ts">
import type { NavArea } from '@/config/nav'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Search } from '@lucide/vue'
import CommandMenu from './CommandMenu.vue'
import UserMenu from './UserMenu.vue'
import AppLogo from '@/components/AppLogo.vue'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from '@/components/ui/sidebar'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useSite } from '@/composables/useSite'
import { useUnreadPolling } from '@/composables/useUnreadPolling'
import { activeNavItem, NAV_AREA_LABELS, visibleNav } from '@/config/nav'
import { unreadBadgeText } from '@/lib/notifications'
import { CONSOLE_BASE } from '@/lib/paths'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const { landingEnabled } = useSite()
const { isMobile, setOpenMobile } = useSidebar()
const { unread } = useUnreadPolling()
const unreadText = computed(() => unreadBadgeText(unread.value))

const all = computed(() => visibleNav(auth.can))
const active = computed(() => activeNavItem(all.value, route.path))
const hasAdmin = computed(() => all.value.some(g => g.area === 'admin'))
const area = ref<NavArea>('use')
// The area follows the page; pages outside the menu (profile) keep the current one.
watch(active, (a) => {
  if (a)
    area.value = a.area
}, { immediate: true })
const groups = computed(() => all.value.filter(g => g.area === area.value))

/** Switching goes to the first page of the other area, so menu and content always agree. */
function switchArea(v: unknown) {
  if (v !== 'use' && v !== 'admin')
    return
  area.value = v
  const first = all.value.find(g => g.area === v)?.items[0]
  if (first && active.value?.area !== v)
    void router.push(first.to)
}

const menuOpen = ref(false)

// Close the mobile drawer after navigating.
watch(() => route.fullPath, () => {
  if (isMobile.value)
    setOpenMobile(false)
})
</script>

<template>
  <Sidebar collapsible="icon" variant="inset">
    <SidebarHeader class="gap-3 px-2 pt-2 pb-1 group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-0">
      <div class="flex items-center justify-between gap-1 group-data-[collapsible=icon]:flex-col">
        <RouterLink :to="landingEnabled ? '/' : CONSOLE_BASE" class="focus-visible:ring-ring min-w-0 rounded-md px-1 outline-none focus-visible:ring-2 group-data-[collapsible=icon]:px-0 group-data-[collapsible=icon]:[&_[title]]:hidden" :aria-label="landingEnabled ? '返回首页' : '返回概览'">
          <AppLogo />
        </RouterLink>
        <SidebarTrigger class="text-muted-foreground hidden md:inline-flex" />
      </div>
      <button
        type="button"
        class="border-sidebar-border bg-background/70 text-muted-foreground hover:text-foreground focus-visible:ring-ring flex h-8 w-full items-center gap-2 rounded-md border px-2 text-sm outline-none transition-colors focus-visible:ring-2 group-data-[collapsible=icon]:size-8 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0"
        aria-label="搜索页面"
        aria-keyshortcuts="Control+K"
        @click="menuOpen = true"
      >
        <Search class="size-4 shrink-0" aria-hidden="true" />
        <span class="group-data-[collapsible=icon]:hidden">搜索</span>
        <kbd class="ml-auto font-sans text-xs group-data-[collapsible=icon]:hidden">Ctrl K</kbd>
      </button>
      <ToggleGroup
        v-if="hasAdmin"
        :model-value="area"
        type="single"
        :spacing="0.5"
        class="bg-sidebar-accent grid w-full grid-cols-2 rounded-lg p-0.5 group-data-[collapsible=icon]:w-8 group-data-[collapsible=icon]:grid-cols-1"
        aria-label="控制台区域"
        data-testid="nav-area"
        @update:model-value="switchArea"
      >
        <ToggleGroupItem
          v-for="(label, key) in NAV_AREA_LABELS" :key="key" :value="key"
          class="data-[state=on]:bg-background text-muted-foreground data-[state=on]:text-foreground h-7 w-full min-w-0 rounded-md px-0 text-sm hover:bg-transparent data-[state=on]:shadow-xs group-data-[collapsible=icon]:text-[11px]"
        >
          {{ label }}
        </ToggleGroupItem>
      </ToggleGroup>
    </SidebarHeader>
    <SidebarContent class="gap-1 py-1">
      <SidebarGroup v-for="(group, gi) in groups" :key="group.label ?? gi" class="px-2 py-1 group-data-[collapsible=icon]:px-0">
        <SidebarGroupLabel v-if="group.label" class="text-muted-foreground h-7 px-2 text-xs font-normal">
          {{ group.label }}
        </SidebarGroupLabel>
        <SidebarMenu class="gap-px group-data-[collapsible=icon]:items-center">
          <SidebarMenuItem v-for="item in group.items" :key="item.to">
            <SidebarMenuButton
              as-child
              :is-active="active?.item.to === item.to"
              :tooltip="item.badge === 'unread' && unreadText ? `${item.title}（${unreadText} 条未读）` : item.title"
            >
              <RouterLink :to="item.to" :aria-label="item.badge === 'unread' && unreadText ? `${item.title}，${unreadText} 条未读` : undefined">
                <span class="relative flex shrink-0">
                  <component :is="item.icon" class="size-4" :class="active?.item.to === item.to ? 'text-action' : 'text-muted-foreground'" />
                  <!-- Collapsed (icon-only) sidebar: a dot instead of the count. -->
                  <span v-if="item.badge === 'unread' && unreadText" class="bg-action ring-sidebar absolute -top-0.5 -right-0.5 hidden size-2 rounded-full ring-2 group-data-[collapsible=icon]:block" aria-hidden="true" />
                </span>
                <span>{{ item.title }}</span>
              </RouterLink>
            </SidebarMenuButton>
            <SidebarMenuBadge v-if="item.badge === 'unread' && unreadText" class="text-action peer-hover/menu-button:text-action peer-data-active/menu-button:text-action text-xs font-semibold" data-testid="nav-unread-badge">
              {{ unreadText }}
            </SidebarMenuBadge>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarGroup>
    </SidebarContent>
    <SidebarFooter class="p-2 group-data-[collapsible=icon]:px-0">
      <UserMenu />
    </SidebarFooter>
    <SidebarRail />
  </Sidebar>
  <CommandMenu v-model:open="menuOpen" :groups="all" />
</template>
