<script setup lang="ts">
import type { Channel, ChannelHosting } from '@/lib/types'
import { computed, onMounted, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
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
  if (enabled && (!userId.value || !prefix.value.trim() || rate.value === '' || !Number.isFinite(shareBps) || shareBps < 0 || shareBps > 10000)) {
    toast.error('请选择托管人、填写账号前缀及 0–100% 的分成比例')
    return
  }
  busy.value = true
  try {
    await channelsApi.configureHosting(props.channel.id, enabled
      ? { userId: userId.value, prefix: prefix.value.trim(), shareBps }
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
          <label class="space-y-1 text-sm">
            <span>托管人</span>
            <select v-model="userId" class="border-input bg-background h-9 w-full rounded-md border px-2" required>
              <option value="">选择共享用户</option>
              <option v-for="share in recipients" :key="share.userId" :value="share.userId">{{ share.displayName }}</option>
            </select>
          </label>
          <label class="space-y-1 text-sm">
            <span>账号前缀（不含斜杠）</span>
            <Input v-model="prefix" required />
          </label>
          <label class="space-y-1 text-sm">
            <span>分成比例（%）</span>
            <Input v-model="rate" type="number" min="0" max="100" step="0.01" required />
          </label>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button size="sm" type="submit" :disabled="busy || !recipients.length">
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
