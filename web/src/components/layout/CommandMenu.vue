<script setup lang="ts">
import type { RouteLocationRaw } from 'vue-router'
import type { NavGroup } from '@/config/nav'
import { useEventListener } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Boxes, BookOpen, Cable, FileSearch, KeyRound, Moon, Sun, Ticket, UserRound, Users } from '@lucide/vue'
import { CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { useSite } from '@/composables/useSite'
import { useTheme } from '@/composables/useTheme'
import { useAuthStore } from '@/stores/auth'

/** Ctrl / Cmd + K: open a page, start a common task, or search the lists for what was typed. */
defineProps<{ groups: NavGroup[] }>()
const open = defineModel<boolean>('open', { required: true })
const router = useRouter()
const { docsUrl } = useSite()
const auth = useAuthStore()
const theme = useTheme()

const text = ref('')
watch(open, (v) => {
  if (!v)
    text.value = ''
})
const q = computed(() => text.value.trim())
/** Lists that can be searched for the typed text. */
const searches = computed(() => (q.value
  ? [
      { key: 'plaza', icon: Boxes, label: '在模型广场中搜索', to: { path: '/console/plaza', query: { q: q.value } }, show: true },
      { key: 'request', icon: FileSearch, label: '查找请求 ID', to: { path: '/console/logs', query: { requestId: q.value, kind: 'all' } }, show: q.value.length >= 8 },
      { key: 'channels', icon: Cable, label: '在渠道中搜索', to: { path: '/console/channels', query: { q: q.value } }, show: true },
      { key: 'users', icon: Users, label: '在用户中搜索', to: { path: '/console/admin/users', query: { q: q.value } }, show: auth.can('users.read') },
    ].filter(s => s.show)
  : []))

useEventListener('keydown', (e: KeyboardEvent) => {
  if (e.key.toLowerCase() === 'k' && (e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey) {
    e.preventDefault()
    open.value = !open.value
  }
})

function toggleTheme() {
  theme.setTheme(theme.resolved.value === 'dark' ? 'light' : 'dark')
  open.value = false
}
function go(to: RouteLocationRaw) {
  open.value = false
  void router.push(to)
}
function openDocs() {
  open.value = false
  window.open(docsUrl.value ?? '', '_blank', 'noopener')
}
</script>

<template>
  <CommandDialog v-model:open="open" title="搜索" description="输入页面名称、操作或关键词，回车打开">
    <CommandInput placeholder="搜索页面、操作，或直接输入关键词" @update:model-value="(v: string) => (text = v)" />
    <CommandList class="max-h-96">
      <CommandEmpty>没有匹配的页面</CommandEmpty>
      <CommandGroup v-if="!q || '创建 API Key 使用兑换码 切换深色 浅色主题'.includes(q)" heading="操作">
        <CommandItem v-if="auth.can('keys.own')" value="new-key" @select="go({ path: '/console/keys', query: { new: '1' } })">
          <KeyRound class="text-muted-foreground" />
          创建 API Key
        </CommandItem>
        <CommandItem value="redeem" @select="go('/console/billing')">
          <Ticket class="text-muted-foreground" />
          使用兑换码
        </CommandItem>
        <CommandItem value="theme" @select="toggleTheme">
          <component :is="theme.resolved.value === 'dark' ? Sun : Moon" class="text-muted-foreground" />
          切换为{{ theme.resolved.value === 'dark' ? '浅色' : '深色' }}主题
        </CommandItem>
      </CommandGroup>
      <CommandGroup v-for="(g, i) in groups" :key="i" :heading="g.label ?? '常用'">
        <CommandItem v-for="item in g.items" :key="item.to" :value="item.to" @select="go(item.to)">
          <component :is="item.icon" class="text-muted-foreground" />
          {{ item.title }}
        </CommandItem>
      </CommandGroup>
      <CommandGroup v-if="searches.length" heading="搜索">
        <CommandItem v-for="s in searches" :key="s.key + q" :value="s.key" @select="go(s.to)">
          <component :is="s.icon" class="text-muted-foreground" />
          <span class="truncate">{{ s.label }}「{{ q }}」</span>
        </CommandItem>
      </CommandGroup>
      <CommandGroup heading="其他">
        <CommandItem value="profile" @select="go('/console/settings/profile')">
          <UserRound class="text-muted-foreground" />
          个人设置
        </CommandItem>
        <CommandItem v-if="docsUrl" value="docs" @select="openDocs">
          <BookOpen class="text-muted-foreground" />
          文档
        </CommandItem>
      </CommandGroup>
    </CommandList>
  </CommandDialog>
</template>
