<script setup lang="ts">
import type { ChannelHosting, IncomingShare } from '@/lib/types'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/api'
import { channelsApi } from '@/lib/endpoints'

const props = defineProps<{ item: IncomingShare, hosting: ChannelHosting }>()
const emit = defineEmits<{ changed: [] }>()
const candidates = computed(() => {
  const prefix = `${props.hosting.prefix}/`
  return (props.hosting.availableModels ?? []).flatMap((model) => {
    const alias = model.slice(prefix.length)
    return model.startsWith(prefix) && alias && !alias.includes('/') && !props.item.models.includes(alias)
      ? [{ model, alias }]
      : []
  })
})
const selected = ref((props.hosting.publicModels ?? []).filter(model => candidates.value.some(candidate => candidate.model === model)))
const busy = ref(false)

async function save(publicModels: string[]) {
  busy.value = true
  try {
    await channelsApi.publishHosting(props.item.channelId, { version: props.hosting.version, publicModels })
    toast.success(publicModels.length ? '已发布到公共模型池' : '已取消公开')
  }
  catch (err) {
    toast.error(errorMessage(err))
  }
  finally {
    emit('changed')
    busy.value = false
  }
}
</script>

<template>
  <div class="bg-muted/40 mt-3 space-y-3 rounded-md border p-3 text-sm">
    <div>
      <p class="font-medium">
        托管模型 · {{ hosting.shareBps / 100 }}% 分成
      </p>
      <p class="text-muted-foreground">
        公共池使用下列模型名。向上游发请求时会保留账号前缀。
      </p>
    </div>
    <div class="grid gap-1 sm:grid-cols-2">
      <label v-for="{ model, alias } in candidates" :key="model" class="flex min-w-0 items-center gap-2">
        <input v-model="selected" type="checkbox" :value="model" :disabled="busy">
        <span class="truncate">{{ alias }}</span>
      </label>
    </div>
    <div class="flex flex-wrap gap-2">
      <Button size="sm" :disabled="busy || !selected.length" @click="save(selected)">
        保存并公开
      </Button>
      <Button v-if="hosting.publicModels?.length" size="sm" variant="outline" :disabled="busy" @click="save([])">
        取消公开
      </Button>
    </div>
  </div>
</template>
