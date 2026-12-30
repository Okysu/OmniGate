<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { BookOpen, ChevronsUpDown, House, LogOut, Monitor, Moon, Sun, UserRound } from '@lucide/vue'
import { toast } from 'vue-sonner'
import UserAvatar from '@/components/UserAvatar.vue'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem, useSidebar } from '@/components/ui/sidebar'
import { useSite } from '@/composables/useSite'
import { useTheme } from '@/composables/useTheme'
import { errorMessage } from '@/lib/api'
import { ROLE_LABELS } from '@/lib/format'
import { useAuthStore } from '@/stores/auth'
import { useSystemStore } from '@/stores/system'

const auth = useAuthStore()
const router = useRouter()
const system = useSystemStore()
const { isMobile } = useSidebar()
const { docsUrl, landingEnabled } = useSite()
const { preference, setTheme } = useTheme()
const loggingOut = ref(false)

const themes = [
  { value: 'light', label: '浅色', icon: Sun },
  { value: 'dark', label: '深色', icon: Moon },
  { value: 'system', label: '跟随系统', icon: Monitor },
] as const
function pickTheme(v: unknown) {
  if (v === 'light' || v === 'dark' || v === 'system')
    setTheme(v)
}

async function logout() {
  loggingOut.value = true
  try {
    await auth.logout()
  }
  catch (err) {
    // Session is cleared locally regardless; surface the server error anyway.
    toast.error('退出登录时出错', { description: errorMessage(err) })
  }
  finally {
    loggingOut.value = false
    await router.replace({ name: 'login' })
  }
}
</script>

<template>
  <SidebarMenu v-if="auth.user">
    <SidebarMenuItem>
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <SidebarMenuButton size="lg" aria-label="用户菜单">
            <UserAvatar :name="auth.user.displayName" :src="auth.user.avatarUrl" />
            <span class="grid min-w-0 flex-1 text-left leading-tight">
              <span class="truncate text-sm font-medium">{{ auth.user.displayName }}</span>
              <span class="text-muted-foreground truncate text-xs font-normal">{{ ROLE_LABELS[auth.user.role] }}</span>
            </span>
            <ChevronsUpDown class="text-muted-foreground ml-auto" aria-hidden="true" />
          </SidebarMenuButton>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" :side="isMobile ? 'top' : 'right'" class="w-60">
          <DropdownMenuLabel class="text-muted-foreground truncate text-xs font-normal">
            {{ auth.user.email ?? '未设置邮箱' }}
          </DropdownMenuLabel>
          <DropdownMenuItem @select="router.push('/console/settings/profile')">
            <UserRound />
            个人设置
          </DropdownMenuItem>
          <DropdownMenuItem v-if="docsUrl" as-child>
            <a :href="docsUrl" target="_blank" rel="noopener noreferrer">
              <BookOpen />
              文档
            </a>
          </DropdownMenuItem>
          <DropdownMenuItem v-if="landingEnabled" @select="router.push('/')">
            <House />
            产品首页
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuRadioGroup :model-value="preference" aria-label="主题" @update:model-value="pickTheme">
            <DropdownMenuRadioItem v-for="t in themes" :key="t.value" :value="t.value" @select.prevent="pickTheme(t.value)">
              <component :is="t.icon" />
              {{ t.label }}
            </DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" :disabled="loggingOut" @select="logout">
            <LogOut />
            退出登录
          </DropdownMenuItem>
          <p v-if="system.info?.version" class="text-muted-foreground truncate px-2 pt-1 pb-0.5 font-mono text-[11px]">
            {{ system.info.version }}
          </p>
        </DropdownMenuContent>
      </DropdownMenu>
    </SidebarMenuItem>
  </SidebarMenu>
</template>
