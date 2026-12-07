<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import PageHeader from '@/components/PageHeader.vue'
import { errorMessage } from '@/lib/api'
import { enrollmentApi, applicationStatuses, type Application } from '@/lib/groupEnrollment'
const route = useRoute()
const items = ref<Application[]>([])
const dates = ref<Record<string,string>>({})
const busy = ref(false)
const error = ref('')
const selected = ref<Application>()
const confirmOpen = ref(false)
async function load() {
  const id = String(route.params.id)
  items.value = []
  error.value = ''
  try { const data = await enrollmentApi.queue(id); if (route.params.id === id) items.value = data }
  catch(e){ error.value = errorMessage(e) }
}
watch(() => route.params.id, load, { immediate: true })
async function decide(a: Application, action: string) {
  if (busy.value) return
  busy.value = true
  try {
    const day = dates.value[a.userId]
    await enrollmentApi.review(String(route.params.id),a.userId,action,a.submissionId,action === 'approved' && day ? new Date(day+'T23:59:59+08:00').toISOString() : undefined)
    confirmOpen.value = false
    await load()
  } catch(e){ error.value = errorMessage(e); confirmOpen.value = false }
  finally {busy.value = false}
}
</script>
<template>
  <div class="mx-auto max-w-3xl space-y-4">
    <PageHeader title="入组审核">
      <template #actions>
        <Button variant="outline" @click="load">
          刷新
        </Button>
      </template>
    </PageHeader>
    <p v-if="error" role="alert" class="text-destructive">
      {{ error }}
    </p>
    <p v-else-if="!items.length">
      暂无入组申请
    </p>
    <Card v-for="a in items" :key="a.submissionId ?? a.userId">
      <CardHeader><CardTitle>{{ a.name }} · {{ applicationStatuses[a.status] }}</CardTitle></CardHeader>
      <CardContent class="space-y-3">
        <dl>
          <div v-for="f in a.fields" :key="f.key" class="grid grid-cols-[minmax(6rem,30%)_1fr] gap-3 py-1">
            <dt class="text-muted-foreground">
              {{ f.label }}
            </dt><dd class="whitespace-pre-wrap break-all">
              {{ a.answers[f.key] || '—' }}
            </dd>
          </div>
        </dl>
        <template v-if="a.status === 'pending'">
          <Label :for="'until-'+a.userId">资格有效至（北京时间，可留空）</Label><Input :id="'until-'+a.userId" v-model="dates[a.userId]" type="date" />
          <div class="flex gap-2">
            <Button :disabled="busy" @click="decide(a,'approved')">
              通过
            </Button><Button variant="outline" :disabled="busy" @click="decide(a,'rejected')">
              驳回
            </Button>
          </div>
        </template>
        <template v-if="a.status === 'approved' || a.status === 'member'">
          <p v-if="a.validUntil">
            有效至 {{ new Date(a.validUntil).toLocaleDateString('zh-CN',{timeZone:'Asia/Shanghai'}) }}
          </p>
          <Button variant="outline" :disabled="busy" @click="selected=a; confirmOpen=true">
            撤销资格
          </Button>
        </template>
      </CardContent>
    </Card>
    <ConfirmDialog v-model:open="confirmOpen" title="撤销入组资格？" confirm-text="撤销" destructive :loading="busy" @confirm="selected && decide(selected,selected.status === 'member' ? 'remove' : 'revoked')">
      {{ selected?.name }} 将移回默认组，组福利随即暂停。
    </ConfirmDialog>
  </div>
</template>
