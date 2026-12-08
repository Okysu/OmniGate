<script setup lang="ts">

import type { QueryKey, WorkspaceSummary } from '@/lib/workspaces'
import { computed, onMounted, ref } from 'vue'
import CopyButton from '@/components/CopyButton.vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { errorMessage } from '@/lib/api'

import { workspaceApi } from '@/lib/workspaces'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{ manage?: boolean }>()
const auth = useAuthStore()
const summary = ref<WorkspaceSummary>()
const label = ref('')
const keyName = ref('')
const selected = ref<string[]>([])
const keys = ref<QueryKey[]>([])
const secret = ref('')
const error = ref('')
const busy = ref(false)
const canBill = computed(() => auth.can('billing.own'))

async function run(fn: () => Promise<void>) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try { await fn() }
  catch (err) { error.value = errorMessage(err) }
  finally { busy.value = false }
}
async function load() {
  summary.value = await workspaceApi.summary()
  label.value = summary.value.workspaces.find(w => w.id === summary.value?.currentWorkspaceId)?.name ?? ''
  if (props.manage && canBill.value)
    keys.value = (await workspaceApi.keys()).items
}

onMounted(() => run(load))

function toggle(id: string, enabled: boolean) {
  selected.value = enabled ? [...new Set([...selected.value, id])] : selected.value.filter(i => i !== id)
}
const location = window.location
async function switchTo(id: string) {
  await workspaceApi.switchTo(id)
  location.reload()
}
async function rename() {
  await workspaceApi.rename(label.value)
  await load()
}
async function revoke(id: string) {
  await workspaceApi.revoke(id)
  secret.value = ''
  await load()
}
async function issue() {
  secret.value = (await workspaceApi.issue(keyName.value, selected.value)).token
  keyName.value = ''
  selected.value = []
  await load()
}
</script>

<template>
  <Card v-if="manage || error || (summary && summary.workspaces.length > 1)">
    <CardHeader><CardTitle>个人工作区</CardTitle></CardHeader>
    <CardContent class="space-y-5">
      <p v-if="error" role="alert" class="text-destructive text-sm">
        {{ error }}
      </p>
      <template v-if="summary">
        <div class="flex flex-wrap gap-3 text-sm">
          <span v-for="(amount, currency) in summary.availableByCurrency" :key="currency">合计可用余额 <strong>{{ amount }} {{ currency }}</strong></span>
        </div>
        <Table>
          <TableHeader><TableRow><TableHead>工作区</TableHead><TableHead>可用余额</TableHead><TableHead>有效订阅</TableHead><TableHead /></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="ws in summary.workspaces" :key="ws.id">
              <TableCell>
                {{ ws.name }}
                <CopyButton v-if="manage" :value="ws.id" label="复制工作区 ID" />
              </TableCell>
              <TableCell>{{ ws.wallet ? ws.wallet.available + ' ' + ws.wallet.currency : '—' }}</TableCell>
              <TableCell>{{ ws.subscriptions?.map(s => s.plan.name).join('、') || '—' }}</TableCell>
              <TableCell class="text-right">
                <span v-if="ws.id === summary.currentWorkspaceId">当前</span><Button v-else size="sm" variant="outline" :disabled="busy" @click="run(() => switchTo(ws.id))">
                  切换
                </Button>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <template v-if="manage">
          <form class="flex flex-wrap items-end gap-2" @submit.prevent="run(rename)">
            <div class="grid gap-2">
              <Label for="ws-name">当前工作区名称</Label><Input id="ws-name" v-model="label" maxlength="80" required />
            </div>
            <Button variant="outline" :disabled="busy || !label.trim()">
              保存名称
            </Button>
          </form>
          <section v-if="canBill" class="space-y-3 border-t pt-4">
            <h3 class="font-medium">
              只读查询 Key
            </h3>
            <p class="text-muted-foreground text-sm">
              用于 GET /v1/workspaces/account，可查询所选工作区的余额和套餐。通过 workspace_id 指定单个工作区。
            </p>
            <div v-for="key in keys" :key="key.id" class="flex flex-wrap items-center gap-2 text-sm">
              <strong>{{ key.name }}</strong><span>{{ summary.workspaces.filter(w => key.workspaceIds.includes(w.id)).map(w => w.name).join('、') }}</span>
              <Button variant="outline" size="sm" :disabled="busy" @click="run(() => revoke(key.id))">
                撤销
              </Button>
            </div>
            <form class="space-y-3" @submit.prevent="run(issue)">
              <Label for="ws-key">查询 Key 名称</Label><Input id="ws-key" v-model="keyName" class="max-w-sm" maxlength="80" required />
              <div class="flex flex-wrap gap-3">
                <Label v-for="ws in summary.workspaces.filter(w => w.wallet)" :key="ws.id"><Checkbox :model-value="selected.includes(ws.id)" @update:model-value="toggle(ws.id, $event === true)" />{{ ws.name }}</Label>
              </div>
              <Button variant="outline" :disabled="busy || !selected.length || !keyName.trim()">
                创建查询 Key
              </Button>
            </form>
            <div v-if="secret" class="space-y-2" role="status">
              <Label for="ws-secret">请保存此 Key，仅显示一次</Label><Input id="ws-secret" :model-value="secret" readonly class="font-mono" />
              <CopyButton :value="secret" label="复制查询 Key" show-label />
              <Button variant="ghost" size="sm" @click="secret = ''">
                已保存
              </Button>
            </div>
          </section>
        </template>
      </template>
    </CardContent>
  </Card>
</template>
