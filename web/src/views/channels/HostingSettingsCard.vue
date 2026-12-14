<script setup lang="ts">
import type { Channel, ChannelHosting } from '@/lib/types'
import { computed, onMounted, ref } from 'vue'
import { toast } from 'vue-sonner'
import FormField from '@/components/FormField.vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { errorMessage } from '@/lib/api'
import { channelsApi } from '@/lib/endpoints'

const props = defineProps<{ channel: Channel }>()
const current = ref<ChannelHosting | null>(null)
const userId = ref('')
const prefix = ref('')
const rate = ref('15')
const busy = ref(false)
const loaded = ref(false)
const problem = ref('')
const recipients = computed(() => (props.channel.shares ?? []).filter(share => share.status !== 'declined' && share.userId !== props.channel.owner.id))
const prefixOptions = computed(() => {
  const mappings = props.channel.models ?? []
  const logicalModels = new Set(mappings.map(mapping => mapping.model))
  const prefixes = new Set<string>()
  const encoder = new TextEncoder()
  for (const { model, upstreamModel } of mappings) {
    const slash = model.indexOf('/')
    if (slash <= 0)
      continue
    const candidate = model.slice(0, slash)
    const alias = model.slice(slash + 1)
    if (/\s/.test(candidate) || encoder.encode(candidate).length > 200 || !alias || alias.includes('/') || logicalModels.has(alias))
      continue
    if (upstreamModel.startsWith(`${candidate}/`) && upstreamModel.length > slash + 1)
      prefixes.add(candidate)
  }
  return [...prefixes].sort()
})
const selectedPrefix = computed(() =>
  prefixOptions.value.includes(prefix.value)
    ? prefix.value
    : prefixOptions.value.length === 1 ? prefixOptions.value[0] : undefined,
)

async function load() {
  problem.value = ''
  try {
    const { hosting } = await channelsApi.hosting(props.channel.id)
    current.value = hosting
    userId.value = hosting?.userId ?? ''
    prefix.value = hosting?.prefix ?? ''
    rate.value = hosting ? String(hosting.shareBps / 100) : '15'
    loaded.value = true
  }
  catch (err) {
    problem.value = errorMessage(err)
    loaded.value = false
  }
}

onMounted(load)

async function save(enabled: boolean) {
  const shareBps = Math.round(Number(rate.value) * 100)
  if (enabled && (!userId.value || !selectedPrefix.value || rate.value === '' || !Number.isFinite(shareBps) || shareBps < 0 || shareBps > 10000)) {
    toast.error('请选择托管人和账号前缀，并填写 0–100% 的分成比例')
    return
  }
  busy.value = true
  try {
    await channelsApi.configureHosting(props.channel.id, enabled
      ? { userId: userId.value, prefix: selectedPrefix.value, shareBps }
      : { userId: null })
    toast.success(enabled ? '托管配置已保存' : '托管已关闭')
    await load()
  }
  catch (err) {
    toast.error(errorMessage(err))
  }
  finally {
    busy.value = false
  }
}
</script>

<template>
  <Card>
    <CardHeader>
      <CardTitle class="text-sm">
        渠道托管
      </CardTitle>
      <CardDescription>选择已邀请的用户管理公开模型。保存托管设置后，由托管人在「共享给我的」确认发布。</CardDescription>
    </CardHeader>
    <CardContent>
      <p v-if="problem" class="text-destructive text-sm">
        {{ problem }}
      </p>
      <form v-else-if="loaded" class="space-y-4" @submit.prevent="save(true)">
        <p class="text-muted-foreground text-sm">
          {{ current ? `当前公开 ${current.publicModels?.length ?? 0} 个模型` : '未开启托管' }}
        </p>
        <div class="grid gap-3 sm:grid-cols-3">
          <FormField label="托管人" for="hosting-recipient" class="min-w-0">
            <Select v-model="userId" :disabled="busy || !recipients.length">
              <SelectTrigger id="hosting-recipient" class="w-full">
                <SelectValue placeholder="选择共享用户" />
              </SelectTrigger>
              <SelectContent position="popper">
                <SelectItem v-for="share in recipients" :key="share.userId" :value="share.userId">
                  {{ share.displayName }}
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="账号前缀" for="hosting-prefix" class="min-w-0">
            <Select :model-value="selectedPrefix" :disabled="busy || prefixOptions.length < 2" @update:model-value="value => prefix = String(value ?? '')">
              <SelectTrigger id="hosting-prefix" class="w-full">
                <SelectValue :placeholder="prefixOptions.length ? '选择账号前缀' : '模型映射中没有可用前缀'" />
              </SelectTrigger>
              <SelectContent position="popper">
                <SelectItem v-for="option in prefixOptions" :key="option" :value="option">
                  {{ option }}
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="分成比例（%）" for="hosting-rate" class="min-w-0">
            <Input id="hosting-rate" v-model="rate" type="number" min="0" max="100" step="0.01" required />
          </FormField>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button size="sm" type="submit" :disabled="busy || !userId || !selectedPrefix">
            保存托管配置
          </Button>
          <Button v-if="current" size="sm" type="button" variant="outline" :disabled="busy" @click="save(false)">
            关闭托管
          </Button>
        </div>
      </form>
    </CardContent>
  </Card>
</template>
