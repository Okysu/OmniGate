<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, Home, LayoutDashboard } from '@lucide/vue'
import AppLogo from '@/components/AppLogo.vue'
import { Button } from '@/components/ui/button'
import { CONSOLE_BASE, isConsolePath } from '@/lib/paths'

const route = useRoute()
/** Rendered inside the console shell (vs. the public catch-all). */
const inConsole = computed(() => isConsolePath(route.path))

function back() {
  if (window.history.length > 1)
    window.history.back()
}
</script>

<template>
  <div :class="inConsole ? '' : 'bg-background flex min-h-svh flex-col px-5 sm:px-10'" data-enter>
    <header v-if="!inConsole" class="border-border mx-auto flex h-[72px] w-full max-w-[1280px] items-center border-b">
      <RouterLink to="/" class="focus-visible:ring-ring rounded-md outline-none focus-visible:ring-2" aria-label="返回首页">
        <AppLogo />
      </RouterLink>
    </header>
    <div class="flex flex-1 flex-col items-center justify-center gap-5 py-24 text-center">
      <p class="enter-line text-muted-foreground/60 font-mono text-7xl font-semibold tracking-tight tabular-nums sm:text-8xl" style="--enter-delay: 0ms">
        404
      </p>
      <div class="enter-item space-y-2" style="--enter-delay: 90ms">
        <h1 class="text-2xl font-semibold tracking-tight">
          页面不存在
        </h1>
        <p class="text-muted-foreground max-w-md text-sm leading-relaxed break-all">
          找不到 <code class="bg-muted rounded px-1.5 py-0.5 font-mono text-xs">{{ route.path }}</code>，它可能已被移动或从未存在。
        </p>
      </div>
      <div class="enter-item flex flex-wrap justify-center gap-2.5 pt-2" style="--enter-delay: 160ms">
        <Button variant="outline" @click="back">
          <ArrowLeft />
          返回上一页
        </Button>
        <Button v-if="inConsole" as-child>
          <RouterLink :to="CONSOLE_BASE">
            <LayoutDashboard />
            回到概览
          </RouterLink>
        </Button>
        <template v-else>
          <Button variant="outline" as-child>
            <RouterLink to="/">
              <Home />
              返回首页
            </RouterLink>
          </Button>
          <Button as-child>
            <RouterLink :to="CONSOLE_BASE">
              <LayoutDashboard />
              进入控制台
            </RouterLink>
          </Button>
        </template>
      </div>
    </div>
  </div>
</template>
