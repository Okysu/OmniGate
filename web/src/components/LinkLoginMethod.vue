<script setup lang="ts">
import type { AuthProvider } from '@/lib/types'
import { computed, onMounted, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { errorMessage } from '@/lib/api'
import { authApi } from '@/lib/endpoints'
import { workspaceApi } from '@/lib/workspaces'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const providers = ref<AuthProvider[]>([])
const sources = computed(() => providers.value.filter(p => auth.user?.identities.some(i => i.provider === p.id)))
const source = ref('')
const target = ref('')
const pending = ref<{ provider: string, account: string }>()
const error = ref('')
const busy = ref(false)

async function run(fn: () => Promise<void>) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try { await fn() }
  catch (err) { error.value = errorMessage(err) }
  finally { busy.value = false }
}

onMounted(() => run(async () => {
  providers.value = (await authApi.providers()).providers
  source.value = sources.value[0]?.id ?? ''
  target.value = providers.value.find(p => p.id !== source.value)?.id ?? source.value
  const stage = new URLSearchParams(location.search).get('link')
  if (stage === 'confirm') pending.value = await workspaceApi.pending()
  if (stage === 'mismatch') error.value = '首次验证请选择属于当前工作区的登录账号。'
}))

function returnToProfile() { window.location.replace(window.location.pathname) }
async function cancelLink() {
  await workspaceApi.cancel()
  returnToProfile()
}
async function confirm() {
  await workspaceApi.confirm()
  returnToProfile()
}
async function startLink() {
  window.location.assign((await workspaceApi.link(source.value, target.value)).url)
}
</script>

<template>
  <section class="space-y-3 border-t pt-4">
    <h3 class="font-medium">
      绑定新的登录方式
    </h3>
    <p class="text-muted-foreground text-sm">
      依次验证两个账号并确认绑定后，两边的登录方式都可以访问双方已有的工作区。
    </p>
    <p v-if="error" role="alert" class="text-destructive text-sm">
      {{ error }}
    </p>
    <div v-if="pending" class="space-y-2">
      <p>已验证 {{ pending.provider }} · {{ pending.account }}</p>
      <Button :disabled="busy" @click="run(confirm)">
        确认绑定
      </Button>
      <Button variant="ghost" :disabled="busy" @click="run(cancelLink)">
        取消
      </Button>
    </div>
    <div v-else class="flex flex-wrap items-end gap-3">
      <div class="grid gap-2">
        <Label for="ws-source">验证当前账号</Label>
        <Select v-model="source">
          <SelectTrigger id="ws-source">
            <SelectValue placeholder="选择登录方式" />
          </SelectTrigger><SelectContent>
            <SelectItem v-for="p in sources" :key="p.id" :value="p.id">
              {{ p.displayName }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div class="grid gap-2">
        <Label for="ws-target">要绑定的账号</Label>
        <Select v-model="target">
          <SelectTrigger id="ws-target">
            <SelectValue placeholder="选择登录方式" />
          </SelectTrigger><SelectContent>
            <SelectItem v-for="p in providers" :key="p.id" :value="p.id">
              {{ p.displayName }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <Button :disabled="busy || !source || !target" @click="run(startLink)">
        开始验证
      </Button>
    </div>
  </section>
</template>
