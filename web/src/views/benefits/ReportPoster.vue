<script setup lang="ts">
/** Shareable poster: the page's artwork with the person's own numbers on it, drawn in the browser. */
import { nextTick, ref, useTemplateRef, watch } from 'vue'
import { Download, Share2 } from '@lucide/vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useSite } from '@/composables/useSite'
import type { Topic } from '@/lib/benefitPages'
import { chineseCount, type AnnualReport } from '@/lib/annualReport'
import { formatNumber } from '@/lib/format'
import TopicArt from './TopicArt.vue'

const props = defineProps<{ page: Topic, report: AnnualReport, persona: string, closing: string, name?: string }>()
const open = defineModel<boolean>('open', { required: true })
const { siteName } = useSite()
const canvas = useTemplateRef('canvas')
const art = useTemplateRef('art')
const showName = ref(true)
const busy = ref(false)
const W = 1080
const H = 1620
const FONT = '"PingFang SC","Microsoft YaHei","Noto Sans SC",system-ui,sans-serif'

function image(src: string, cors = false) {
  return new Promise<HTMLImageElement>((resolve, reject) => {
    const img = new Image()
    if (cors) img.crossOrigin = 'anonymous'
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error('image'))
    img.src = src
  })
}
/** The artwork on screen. A cover from another site that forbids reuse falls back to the page colour. */
async function artwork() {
  const svg = art.value?.querySelector('svg')
  if (svg) {
    const copy = svg.cloneNode(true) as SVGElement
    copy.setAttribute('xmlns', 'http://www.w3.org/2000/svg')
    copy.setAttribute('width', String(W))
    copy.setAttribute('height', String(H))
    return image('data:image/svg+xml;charset=utf-8,' + encodeURIComponent(new XMLSerializer().serializeToString(copy)))
  }
  const src = art.value?.querySelector('img')?.src
  return src ? image(src, true) : null
}
function wrap(g: CanvasRenderingContext2D, text: string, width: number) {
  const lines = ['']
  for (const ch of text) {
    const last = lines.length - 1
    // Closing punctuation never starts a line.
    if (g.measureText(lines[last] + ch).width > width && !'，。、！？；：'.includes(ch)) lines.push(ch)
    else lines[last] += ch
  }
  return lines
}
let round = 0
async function draw() {
  const id = ++round
  busy.value = true
  await nextTick()
  const picture = await artwork().catch(() => null)
  const el = canvas.value
  const g = el?.getContext('2d')
  if (!el || !g || id !== round) return
  el.width = W
  el.height = H
  g.fillStyle = props.page.color
  g.fillRect(0, 0, W, H)
  if (picture) {
    const scale = Math.max(W / picture.width, H / picture.height)
    const w = picture.width * scale
    g.drawImage(picture, (W - w) * (props.page.focus === 'left' ? 0 : props.page.focus === 'right' ? 1 : 0.5), (H - picture.height * scale) / 2, w, picture.height * scale)
  }
  const shade = g.createLinearGradient(0, 0, 0, H)
  for (const [at, alpha] of [[0, 0.55], [0.32, 0.12], [0.5, 0.45], [0.68, 0.82], [1, 0.92]] as const) shade.addColorStop(at, `rgba(0,0,0,${alpha})`)
  g.fillStyle = shade
  g.fillRect(0, 0, W, H)

  const X = 84
  const write = (s: string, x: number, y: number, size: number, weight = 400, alpha = 1) => {
    g.font = `${weight} ${size}px ${FONT}`
    g.fillStyle = `rgba(255,255,255,${alpha})`
    g.fillText(s, x, y)
  }
  const r = props.report
  write(siteName.value, X, 128, 38, 600)
  write(String(r.year), X - 10, 350, 240, 700)
  write(props.page.title, X, 424, 38, 400, 0.9)
  write(showName.value && props.name ? `${props.name} 的年度称号` : '我的年度称号', X, 880, 36, 400, 0.85)
  let size = 128
  do {
    size -= 4
    g.font = `700 ${size}px ${FONT}`
  } while (g.measureText(props.persona).width > W - 2 * X && size > 40)
  write(props.persona, X, 1010, size, 700)
  const tokens = chineseCount(r.tokens)
  const facts: [string, string][] = [['使用天数', `${r.activeDays} 天`], ['Token 总量', [tokens.value, tokens.unit].filter(Boolean).join(' ')], ['成功请求', formatNumber(r.requests)], ['用过的模型', `${r.modelCount} 个`]]
  facts.forEach(([label, value], i) => {
    const x = X + (i % 2) * 470
    const y = 1110 + Math.floor(i / 2) * 142
    write(label, x, y, 28, 400, 0.75)
    write(value, x, y + 62, 54, 600)
  })
  g.font = `400 32px ${FONT}`
  wrap(g, props.closing, W - 2 * X).slice(0, 2).forEach((s, i) => write(s, X, 1420 + i * 48, 32, 400, 0.92))
  write(location.host, X, 1552, 28, 400, 0.75)
  busy.value = false
}
watch([open, showName, () => props.persona, () => props.closing], () => {
  if (open.value) void draw()
}, { flush: 'post' })

function blob() {
  return new Promise<File>((resolve, reject) => canvas.value!.toBlob(b => (b ? resolve(new File([b], `annual-report-${props.report.year}.png`, { type: 'image/png' })) : reject(new Error('blob'))), 'image/png'))
}
async function save() {
  try {
    const url = URL.createObjectURL(await blob())
    const a = document.createElement('a')
    a.href = url
    a.download = `annual-report-${props.report.year}.png`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  catch {
    toast.error('海报保存失败，请长按图片保存')
  }
}
const canShare = typeof navigator !== 'undefined' && !!navigator.canShare?.({ files: [new File([''], 'a.png', { type: 'image/png' })] })
async function share() {
  try {
    await navigator.share({ files: [await blob()] })
  }
  catch (e) {
    if ((e as Error).name !== 'AbortError') toast.error('无法分享，请下载后发送')
  }
}
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="max-h-[94svh] overflow-y-auto sm:max-w-md">
      <DialogTitle>我的年度海报</DialogTitle>
      <DialogDescription>只包含图上的汇总数字，不含对话内容和费用。</DialogDescription>
      <!-- Off screen: the poster reads the artwork from here. -->
      <div ref="art" class="pointer-events-none fixed -left-[2000px] size-40" aria-hidden="true">
        <TopicArt :banner="page.banner" :cover="page.cover" :color="page.color" :focus="page.focus" />
      </div>
      <canvas ref="canvas" class="bg-muted mx-auto aspect-[2/3] h-auto max-h-[62svh] w-auto max-w-full rounded-lg" role="img" :aria-label="`${report.year} 年度海报，${persona}`" :aria-busy="busy" />
      <div class="flex flex-wrap items-center justify-between gap-3">
        <Label class="font-normal"><Switch v-model="showName" />显示昵称</Label>
        <div class="flex gap-2">
          <Button v-if="canShare" variant="outline" :disabled="busy" @click="share">
            <Share2 />分享
          </Button>
          <Button :disabled="busy" @click="save">
            <Download />下载海报
          </Button>
        </div>
      </div>
    </DialogContent>
  </Dialog>
</template>
