<script setup lang="ts">
/** Draws a page's artwork with a platform image model, or reuses an earlier picture. */
import { computed, ref, watch } from 'vue'
import { Sparkles } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import { errorMessage } from '@/lib/api'
import { pageApi, type PageImage } from '@/lib/benefitPages'
import TopicSelect from './TopicSelect.vue'

const props = defineProps<{ models: string[], title: string }>()
const emit = defineEmits<{ pick: [url: string] }>()
const open = defineModel<boolean>('open', { required: true })
const model = ref('')
const size = ref('1536x1024')
const prompt = ref('')
const busy = ref(false)
const error = ref('')
const images = ref<PageImage[]>([])
// Channels do not declare what a model can do: likely ones go first.
const options = computed(() => Object.fromEntries([...props.models].sort((a, b) => Number(drawing(b)) - Number(drawing(a))).map(m => [m, m])))
function drawing(m: string) {
  return /image|dall-?e|flux|seedream|imagen|banana|cogview|wanx|ideogram|recraft|midjourney|kolors|hunyuan-?(?:dit|pic)/i.test(m)
}
async function refresh() {
  try {
    images.value = (await pageApi.images()).items
  }
  catch (e) {
    error.value = errorMessage(e)
  }
}
watch(open, (v) => {
  if (!v) return
  error.value = ''
  if (!model.value) model.value = Object.keys(options.value)[0] ?? ''
  if (!prompt.value) prompt.value = `为主题「${props.title}」绘制一张横幅海报底图。冬夜星空下的营地与远山，暖色篝火，画面主体在右侧，左侧留出干净的暗部用来放标题，电影感光线，细腻插画。画面中不要出现任何文字、数字或标志。`
  void refresh()
})
async function draw() {
  busy.value = true
  error.value = ''
  try {
    const made = await pageApi.draw({ model: model.value, prompt: prompt.value, size: size.value === 'auto' ? '' : size.value })
    images.value = [made, ...images.value]
  }
  catch (e) {
    error.value = errorMessage(e)
    void refresh()
  }
  finally {
    busy.value = false
  }
}
function use(url: string) {
  emit('pick', url)
  open.value = false
}
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="max-h-[90svh] overflow-y-auto sm:max-w-2xl">
      <DialogTitle>用生图模型画封面</DialogTitle>
      <DialogDescription>由平台渠道生成，费用由平台承担，不写入请求日志。生成一次后所有访问者共用这张图。</DialogDescription>
      <p v-if="!models.length" class="text-muted-foreground text-sm">
        没有可用的生图渠道。请先添加一个支持 /v1/images/generations 的平台渠道。
      </p>
      <form v-else class="grid gap-3 text-sm" @submit.prevent="draw">
        <div class="grid gap-3 sm:grid-cols-2">
          <label>模型<TopicSelect v-model="model" label="生图模型" :options="options" /></label>
          <label>尺寸<TopicSelect v-model="size" label="图片尺寸" :options="{ '1536x1024': '横幅 1536 × 1024', '1024x1024': '方形 1024 × 1024', '1024x1536': '竖幅 1024 × 1536', 'auto': '由模型决定' }" /></label>
        </div>
        <label>画面描述<Textarea v-model="prompt" class="min-h-28" maxlength="4000" /></label>
        <Button type="submit" class="w-fit" :disabled="busy || !model || !prompt.trim()">
          <Spinner v-if="busy" /><Sparkles v-else />{{ busy ? '绘制中，可能需要一两分钟' : '生成图片' }}
        </Button>
      </form>
      <p v-if="error" role="alert" class="text-destructive text-sm">
        {{ error }}
      </p>
      <div v-if="images.length" class="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <button v-for="i in images" :key="i.id" type="button" class="focus-visible:ring-ring overflow-hidden rounded-lg border outline-none focus-visible:ring-2" :title="i.prompt" :aria-label="`使用 ${i.model} 生成的图片`" @click="use(i.url)">
          <img :src="i.url" alt="" loading="lazy" class="aspect-[3/2] w-full object-cover">
          <span class="text-muted-foreground block truncate px-2 py-1.5 text-left text-xs">{{ i.model }}</span>
        </button>
      </div>
    </DialogContent>
  </Dialog>
</template>
