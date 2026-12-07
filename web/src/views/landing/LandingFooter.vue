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

/** Closing CTA + directory footer of the public site (landing page and `/models`). */
const auth = useAuthStore()
const system = useSystemStore()
const { siteName, docsUrl } = useSite()
const user = computed(() => auth.user)
const loginTo = loginLocation(CONSOLE_BASE)
const year = new Date().getFullYear()
</script>

<template>
  <footer class="bg-card border-border border-t">
    <div class="mx-auto w-full max-w-[1280px] px-5 sm:px-10">
      <!-- Row 1: Typographic closing band -->
      <div class="border-border/80 flex flex-col gap-6 border-b py-14 sm:py-20 lg:flex-row lg:items-end lg:justify-between">
        <div class="max-w-2xl space-y-3">
          <h2 class="text-3xl leading-[1.15] font-semibold tracking-tight text-balance sm:text-4xl">
            改一个 Base URL，<br>
            <span class="text-muted-foreground">把所有大模型统一到一个入口。</span>
          </h2>
        </div>
        <div class="flex shrink-0 flex-wrap items-center gap-3">
          <Button v-if="user" size="lg" class="h-11 px-6 text-[15px]" as-child>
            <RouterLink :to="CONSOLE_BASE">
              进入控制台
              <ArrowRight class="m-arrow" />
            </RouterLink>
          </Button>
          <Button v-else size="lg" class="h-11 px-6 text-[15px]" as-child>
            <RouterLink :to="loginTo">
              <LogIn />
              立即登录接入
            </RouterLink>
          </Button>
          <Button variant="outline" size="lg" class="h-11 px-5 text-[15px]" as-child>
            <RouterLink to="/models">
              浏览模型广场
              <ArrowRight class="m-arrow" />
            </RouterLink>
          </Button>
        </div>
      </div>

      <!-- Row 2: Directory & legal row -->
      <div class="text-muted-foreground flex flex-col gap-6 py-10 text-sm md:flex-row md:items-center md:justify-between">
        <div class="space-y-1.5">
          <div class="text-foreground flex items-center gap-2.5">
            <AppLogo :show-name="false" />
            <span class="text-[15px] font-semibold tracking-tight">{{ siteName }}</span>
          </div>
          <p class="text-[13px]">
            一个 Key，接入所有大模型 · OpenAI 与 Anthropic 协议兼容
          </p>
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

        <p class="font-mono text-xs">
          © {{ year }} {{ siteName }}<template v-if="system.info?.version">
            · {{ system.info.version }}
          </template>
        </p>
      </div>
    </div>
  </footer>
</template>
