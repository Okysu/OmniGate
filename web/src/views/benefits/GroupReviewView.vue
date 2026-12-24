<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { RefreshCw, Search } from '@lucide/vue'
import Disclosure from '@/components/Disclosure.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableEmpty, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import DataPagination from '@/components/DataPagination.vue'
import PageHeader from '@/components/PageHeader.vue'
import { errorMessage } from '@/lib/api'
import { enrollmentApi, applicationStatuses, type Application } from '@/lib/groupEnrollment'
import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const auth = useAuthStore()
const items = ref<Application[]>([])
const dates = ref<Record<string, string>>({})
const status = ref('all')
const search = ref('')
const page = ref(1)
const pageSize = 20
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const selected = ref<Application>()
const confirmOpen = ref(false)
let loadVersion = 0

const filtered = computed(() => {
  const query = search.value.trim().toLowerCase()
  return items.value.filter(a => (status.value === 'all' || a.status === status.value)
    && (!query || [a.name, ...Object.values(a.answers)].some(value => value.toLowerCase().includes(query))))
})
const visible = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize))
const fieldLabels = computed(() => [...new Set(items.value.flatMap(a => a.fields.map(f => f.label)))])
watch([search, status], () => { page.value = 1 })
watch(() => filtered.value.length, count => { page.value = Math.min(page.value, Math.max(1, Math.ceil(count / pageSize))) })

async function load() {
  const version = ++loadVersion
  loading.value = true
  error.value = ''
  try {
    const rows = await enrollmentApi.queue(String(route.params.id))
    if (version === loadVersion)
      items.value = rows.sort((a, b) => Number(b.status === 'pending') - Number(a.status === 'pending'))
  } catch (err) {
    if (version === loadVersion) {
      items.value = []
      error.value = errorMessage(err)
    }
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

watch(() => route.params.id, () => {
  items.value = []
  dates.value = {}
  selected.value = undefined
  confirmOpen.value = false
  status.value = 'all'
  search.value = ''
  page.value = 1
  void load()
}, { immediate: true })

function canDecide(a: Application) {
  return a.userId !== auth.user?.id || auth.can('users.write')
}

async function decide(a: Application, action: string) {
  if (busy.value || !canDecide(a)) return
  const group = String(route.params.id)
  const day = dates.value[a.userId]
  busy.value = true
  error.value = ''
  try {
    const until = action === 'approved' && day ? new Date(day + 'T23:59:59+08:00').toISOString() : undefined
    await enrollmentApi.review(group, a.userId, action, a.submissionId, until)
    if (group === route.params.id) {
      delete dates.value[a.userId]
      await load()
    }
  } catch (err) {
    if (group === route.params.id) error.value = errorMessage(err)
  } finally {
    confirmOpen.value = false
    busy.value = false
  }
}
</script>

<template>
  <div class="min-w-0 space-y-4">
    <PageHeader title="入组审核">
      <template #actions>
        <Button variant="outline" :disabled="busy || loading" @click="load">
          <RefreshCw :class="{ 'animate-spin': loading }" />刷新
        </Button>
      </template>
    </PageHeader>
    <div class="flex flex-wrap gap-2">
      <div class="relative w-full sm:w-72">
        <Search aria-hidden="true" class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input v-model="search" class="pl-9" aria-label="搜索用户或申请资料" placeholder="搜索用户名、学号或申请资料" />
      </div>
      <Select v-model="status">
        <SelectTrigger aria-label="筛选审核状态" class="w-36">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="all">
            全部状态
          </SelectItem>
          <SelectItem v-for="(label, value) in applicationStatuses" :key="value" :value="value">
            {{ label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>
    <p v-if="error" role="alert" class="text-sm text-destructive">
      {{ error }}
    </p>
    <div class="overflow-hidden rounded-lg border">
      <Table aria-label="入组审核队列" :aria-busy="loading">
        <TableHeader>
          <TableRow>
            <TableHead>用户</TableHead>
            <TableHead>状态</TableHead>
            <TableHead v-if="fieldLabels.length">
              {{ fieldLabels.length === 1 ? fieldLabels[0] : '申请资料' }}
            </TableHead>
            <TableHead>资格有效至（北京时间）</TableHead>
            <TableHead class="text-right">
              操作
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableEmpty v-if="!visible.length" :colspan="fieldLabels.length ? 5 : 4">
            {{ loading ? '正在加载审核队列…' : error ? '未能加载审核队列' : items.length ? '没有匹配的记录' : '暂无入组申请或成员' }}
          </TableEmpty>
          <TableRow v-for="a in visible" :key="a.submissionId ?? a.userId">
            <TableCell class="font-medium">
              {{ a.name }}
            </TableCell>
            <TableCell>
              <Badge :variant="a.status === 'pending' ? 'default' : 'secondary'">
                {{ applicationStatuses[a.status] ?? a.status }}
              </Badge>
            </TableCell>
            <TableCell v-if="fieldLabels.length" class="max-w-80 whitespace-normal break-words">
              <span v-if="!a.fields.length" class="text-muted-foreground">—</span>
              <span v-else-if="a.fields.length === 1 && (a.answers[a.fields[0]!.key]?.length ?? 0) <= 40">
                {{ fieldLabels.length > 1 ? a.fields[0]!.label + ' · ' : '' }}{{ a.answers[a.fields[0]!.key] || '—' }}
              </span>
              <Disclosure v-else>
                <template #title>
                  查看资料（{{ a.fields.length }} 项）
                </template>

                <dl class="mt-2 grid gap-1.5">
                  <div v-for="f in a.fields" :key="f.key">
                    <dt class="text-xs text-muted-foreground">
                      {{ f.label }}
                    </dt>
                    <dd class="whitespace-pre-wrap break-all">
                      {{ a.answers[f.key] || '—' }}
                    </dd>
                  </div>
                </dl>
              </Disclosure>
            </TableCell>
            <TableCell>
              <Input v-if="a.status === 'pending' && canDecide(a)" v-model="dates[a.userId]" type="date" class="h-8 w-36" :aria-label="a.name + ' 的资格有效至，可留空'" title="可留空" />
              <span v-else-if="a.validUntil">{{ new Date(a.validUntil).toLocaleDateString('zh-CN', { timeZone: 'Asia/Shanghai' }) }}</span>
              <span v-else class="text-muted-foreground">—</span>
            </TableCell>
            <TableCell class="text-right">
              <div v-if="a.status === 'pending' && canDecide(a)" class="flex justify-end gap-1">
                <Button size="sm" :disabled="busy || loading" @click="decide(a, 'approved')">
                  通过
                </Button>
                <Button size="sm" variant="outline" :disabled="busy || loading" @click="decide(a, 'rejected')">
                  驳回
                </Button>
              </div>
              <Button v-else-if="(a.status === 'approved' || a.status === 'member') && canDecide(a)" size="sm" variant="ghost" class="text-destructive" :disabled="busy || loading" @click="selected = a; confirmOpen = true">
                撤销资格
              </Button>
              <span v-else class="text-muted-foreground">—</span>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>
    <DataPagination v-if="filtered.length" v-model:page="page" :page-size="pageSize" :total="filtered.length" />
    <ConfirmDialog v-model:open="confirmOpen" title="撤销入组资格？" confirm-text="撤销" destructive :loading="busy" @confirm="selected && decide(selected, selected.status === 'member' ? 'remove' : 'revoked')">
      {{ selected?.name }} 将移回默认组，组福利随即暂停。
    </ConfirmDialog>
  </div>
</template>
