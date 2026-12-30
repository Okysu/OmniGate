<script setup lang="ts">
import { computed } from 'vue'
import { ArrowRight, LogIn } from '@lucide/vue'
import AppLogo from '@/components/AppLogo.vue'
import { Button } from '@/components/ui/button'
import { useSite } from '@/composables/useSite'
import { CONSOLE_BASE, loginLocation } from '@/lib/paths'
import { useAuthStore } from '@/stores/auth'
import { useSystemStore } from '@/stores/system'
import { LANDING_NAV } from './nav'

/** Closing call to action and links of the public site (landing page and `/models`). */
const auth = useAuthStore()
const system = useSystemStore()
const { siteName, docsUrl } = useSite()
const user = computed(() => auth.user)
const loginTo = loginLocation(CONSOLE_BASE)
const year = new Date().getFullYear()
</script>

<template>
  <footer class="bg-sidebar">
    <div class="landing-field dark text-foreground">
      <div class="mx-auto flex w-full max-w-[1200px] flex-col items-start gap-8 px-5 py-20 sm:px-8 sm:py-28 md:flex-row md:items-end md:justify-between">
        <h2 class="landing-title">
          现在就把地址换过来
        </h2>
        <Button size="lg" class="h-12 px-6 text-base" as-child>
          <RouterLink :to="user ? CONSOLE_BASE : loginTo">
            <LogIn v-if="!user" />
            {{ user ? '进入控制台' : '登录并创建 Key' }}
            <ArrowRight v-if="user" class="m-arrow" />
          </RouterLink>
        </Button>
      </div>
    </div>

    <div class="mx-auto w-full max-w-[1200px] px-5 sm:px-8">
      <div class="text-muted-foreground flex flex-col gap-6 py-10 text-sm md:flex-row md:items-center md:justify-between">
        <div class="space-y-1.5">
          <div class="text-foreground flex items-center gap-2.5">
            <AppLogo :show-name="false" />
            <span class="text-[15px] font-semibold">{{ siteName }}</span>
          </div>
        </div>

        <nav class="flex flex-wrap gap-x-6 gap-y-2 text-[14px]" aria-label="页脚导航">
          <RouterLink v-for="n in LANDING_NAV" :key="n.key" :to="n.to" class="m-link hover:text-foreground transition-colors">
            {{ n.label }}
          </RouterLink>
          <a v-if="docsUrl" :href="docsUrl" target="_blank" rel="noopener noreferrer" class="m-link hover:text-foreground transition-colors">文档</a>
          <RouterLink :to="user ? CONSOLE_BASE : loginTo" class="m-link hover:text-foreground transition-colors">
            {{ user ? '控制台' : '登录' }}
          </RouterLink>
        </nav>

        <p class="text-xs">
          © {{ year }} {{ siteName }}<template v-if="system.info?.version">
            · {{ system.info.version }}
          </template>
        </p>
      </div>
    </div>
  </footer>
</template>
