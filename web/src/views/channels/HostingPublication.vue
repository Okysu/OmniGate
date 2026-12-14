<script setup lang="ts">
import type { ChannelHosting, IncomingShare } from '@/lib/types'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import MultiSelect from '@/components/MultiSelect.vue'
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
      ? [{ value: model, label: alias }]
      : []
  })
})
const selected = ref((props.hosting.publicModels ?? []).filter(model => candidates.value.some(candidate => candidate.value === model)))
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
        公开后，公共池显示模型名，向上游发送请求时保留账号前缀。
      </p>
    </div>
    <MultiSelect
      v-model="selected"
      :options="candidates"
      :disabled="busy || !candidates.length"
      :empty-label="candidates.length ? '选择托管模型（可多选）' : '暂无可托管的模型'"
      placeholder="搜索模型名称"
      :max-visible-tags="2"
    />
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
