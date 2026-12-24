<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Pencil, Plus, RefreshCw, Trash2 } from '@lucide/vue'
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card'
import { toast } from 'vue-sonner'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import CopyButton from '@/components/CopyButton.vue'
import FormField from '@/components/FormField.vue'
import MultiSelect from '@/components/MultiSelect.vue'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import PageHeader from '@/components/PageHeader.vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, errorMessage } from '@/lib/api'

interface Traffic {
  quic?: { rttMs: number, activeStreams: number, packetsLost: number, packetsSent: number, retransmittedBytes: number }
  transport?: string
  links?: number
  http2Links?: number
  linkRtts?: number[]
  multiplexed?: boolean
  linkRttMs?: number
  activeStreams?: number
  linkUpSaved?: number
  linkDownSaved?: number
  rates: { upBps: number, downBps: number } | null
  startedAt: string
  clientSaved: number
  upstreamSaved: number
  streamSaved: number
}
function bytes(value: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let i = 0
  while (Math.abs(value) >= 1024 && i < units.length - 1) {
    value /= 1024
    i++
  }
  return `${value.toFixed(i ? 2 : 0)} ${units[i]}`
}
function speed(value: number) {
  return value >= 125000 ? `${(value / 125000).toFixed(2)} Mbps` : `${(value / 125).toFixed(1)} Kbps`
}
function total(t: Traffic) {
  return t.clientSaved + t.upstreamSaved + t.streamSaved + (t.linkUpSaved ?? 0) + (t.linkDownSaved ?? 0)
}
interface Edge {
  transport?: string
  udpPort?: number
  id: string
  enabled: boolean
  managed: boolean
  baseUrl: string
  allChannels: boolean
  channels: Record<string, string> | null
  status: { online: boolean, latencyMs: number | null, pending: number | null, checkedAt: string, traffic?: Traffic }
}
interface Directory {
  items: Edge[]
  channels: { id: string, name: string, host: string, scope?: string, owner?: string }[]
  version: number
}
const path = '/api/admin/edges'
const data = ref<Directory>({ items: [], channels: [], version: 0 })
const options = computed(() => data.value.channels.map(c => ({ label: c.name, value: c.id, hint: c.scope === 'private' ? `私有 · ${c.owner} · ${c.host}` : c.host })))
const names = computed(() => new Map(data.value.channels.map(c => [c.id, c.name])))
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const open = ref(false)
const removing = ref(false)
const current = ref<Edge>()
const form = ref({ id: '', baseUrl: '', transport: 'auto', udpPort: '', channelIds: [] as string[], secret: '', enabled: true, version: 0 })
const changed = computed(() => form.value.channelIds.filter(id => current.value?.channels?.[id] && current.value.channels[id] !== data.value.channels.find(c => c.id === id)?.host))
let timer: number | undefined
let generation = 0
async function load(refresh = false) {
  const seq = ++generation
  loading.value = true
  try {
    const result = await api.get<Directory>(path, { query: refresh ? { refresh: 1 } : {} })
    if (seq === generation) {
      data.value = result
      error.value = ''
    }
  }
  catch (e) {
    if (seq === generation)
      error.value = errorMessage(e)
  }
  finally {
    if (seq === generation)
      loading.value = false
  }
}
onMounted(() => {
  void load()
  timer = window.setInterval(() => {
    if (!open.value && !removing.value && !loading.value && !document.hidden)
      void load()
  }, 5000)
})
onUnmounted(() => window.clearInterval(timer))
watch(open, (show) => {
  if (!show)
    form.value.secret = ''
})
function edit(row?: Edge) {
  current.value = row
  form.value = {
    id: row?.id ?? '',
    transport: row?.transport || 'auto',
    udpPort: row?.udpPort ? String(row.udpPort) : '',
    baseUrl: row?.baseUrl ?? '',
    enabled: row?.enabled ?? true,
    secret: '',
    channelIds: Object.keys(row?.channels ?? {}),
    version: data.value.version,
  }
  open.value = true
}
function generate() {
  form.value.secret = Array.from(crypto.getRandomValues(new Uint8Array(32)), n => n.toString(16).padStart(2, '0')).join('')
}
async function save(remove = false) {
  const payload = { ...form.value, udpPort: Number(form.value.udpPort), allChannels: form.value.channelIds.length === 0 }
  saving.value = true
  try {
    if (remove && current.value)
      await api.delete(`${path}/${current.value.id}`, { query: { version: form.value.version } })
    else if (current.value)
      await api.put(`${path}/${current.value.id}`, payload)
    else
      await api.post(path, payload)
    toast.success(remove ? '节点已删除' : '节点配置已生效')
    open.value = false
    removing.value = false
    await load()
  }
  catch (e) {
    toast.error(errorMessage(e))
  }
  finally {
    saving.value = false
  }
}
function confirmRemove(row: Edge) {
  current.value = row
  form.value.version = data.value.version
  removing.value = true
}
</script>

<template>
  <div class="space-y-5">
    <PageHeader title="边缘节点" description="每 5 秒刷新。延迟为主站探测节点并由节点回连主站的总耗时。">
      <template #actions>
        <Button variant="outline" size="sm" :disabled="loading" @click="load(true)">
          <RefreshCw :class="{ 'animate-spin': loading }" />刷新
        </Button>
        <Button size="sm" :disabled="loading" @click="edit()">
          <Plus />添加节点
        </Button>
      </template>
    </PageHeader>
    <p v-if="error" class="text-destructive text-sm" role="alert">
      {{ error }}，列表可能已过期。
    </p>
    <div class="rounded-lg border bg-card">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>节点 / API Base URL</TableHead>
            <TableHead>接入</TableHead>
            <TableHead>在线状态</TableHead>
            <TableHead>探测延迟</TableHead>
            <TableHead>主站链路 RTT</TableHead>
            <TableHead>上行 / 下行</TableHead>
            <TableHead>压缩净节省</TableHead>
            <TableHead>待补结算</TableHead>
            <TableHead>授权渠道</TableHead>
            <TableHead class="text-right">
              操作
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="row in data.items" :key="row.id">
            <TableCell>
              <div class="font-medium">
                {{ row.id }} <span v-if="!row.managed" class="text-xs text-muted-foreground">环境变量</span>
              </div>
              <div class="flex items-center gap-1 text-xs text-muted-foreground">
                <code>{{ row.baseUrl || '未配置地址' }}</code>
                <CopyButton v-if="row.baseUrl" :value="row.baseUrl" label="复制地址" />
              </div>
            </TableCell>
            <TableCell>{{ row.enabled ? '启用' : '停用' }}</TableCell>
            <TableCell :title="new Date(row.status.checkedAt).toLocaleString()" :class="row.status.online ? 'text-emerald-600 dark:text-emerald-400' : 'text-muted-foreground'">
              {{ !row.baseUrl ? '未探测' : row.status.online ? '在线' : '离线' }}
            </TableCell>
            <TableCell class="tabular-nums">
              {{ row.status.latencyMs == null ? '—' : `${row.status.latencyMs} ms` }}
            </TableCell>
            <TableCell class="tabular-nums">
              <template v-if="row.status.traffic?.quic">
                <div>QUIC · {{ row.status.traffic.quic.rttMs }} ms · {{ row.status.traffic.quic.activeStreams }} 个流</div>
                <div class="text-muted-foreground text-xs" title="当前连接发送端统计，重传量按重复的流数据字节估算">
                  丢包 {{ (100 * row.status.traffic.quic.packetsLost / Math.max(1, row.status.traffic.quic.packetsSent)).toFixed(2) }}% · 重传 {{ bytes(row.status.traffic.quic.retransmittedBytes) }}
                </div>
              </template>
              <span v-else-if="row.status.traffic?.transport === 'quic'" class="text-destructive">QUIC 未连接</span>
              <template v-else-if="row.status.traffic?.multiplexed">
                <div>{{ row.status.traffic.linkRtts?.length ? row.status.traffic.linkRtts.join(' / ') + ' ms' : row.status.traffic.linkRttMs ? `${row.status.traffic.linkRttMs} ms` : '测量中' }}</div>
                <div class="text-muted-foreground">
                  <span v-if="row.status.traffic.http2Links">HTTP/2 × {{ row.status.traffic.http2Links }}</span>
                  <span v-if="(row.status.traffic.links ?? 1) > (row.status.traffic.http2Links ?? 0)">
                    WS × {{ (row.status.traffic.links ?? 1) - (row.status.traffic.http2Links ?? 0) }}
                  </span>
                  · {{ row.status.traffic.activeStreams }} 个流
                </div>
              </template>
              <span v-else>{{ row.status.traffic?.multiplexed === false ? '未连接' : '—' }}</span>
            </TableCell>
            <TableCell class="tabular-nums">
              <template v-if="row.status.traffic?.rates">
                <div>↑ {{ speed(row.status.traffic.rates.upBps) }}</div>
                <div class="text-muted-foreground">
                  ↓ {{ speed(row.status.traffic.rates.downBps) }}
                </div>
              </template>
              <span v-else>—</span>
            </TableCell>
            <TableCell class="tabular-nums">
              <HoverCard v-if="row.status.traffic" :open-delay="150">
                <HoverCardTrigger as-child>
                  <Button type="button" variant="link" class="h-auto p-0 tabular-nums" :class="total(row.status.traffic) > 0 ? 'text-emerald-600' : 'text-foreground'">
                    0 }">
                    {{ bytes(total(row.status.traffic)) }}
                  </Button>
                </HoverCardTrigger>
                <HoverCardContent class="w-auto min-w-52">
                  <div class="space-y-1 text-xs text-muted-foreground">
                    <template v-if="row.status.traffic.linkUpSaved != null">
                      <div>Edge → 主站 {{ bytes(row.status.traffic.linkUpSaved) }}</div>
                      <div>主站 → Edge {{ bytes(row.status.traffic.linkDownSaved ?? 0) }}</div>
                    </template>
                    <div>客户端请求 {{ bytes(row.status.traffic.clientSaved) }}</div>
                    <div>上游请求 {{ bytes(row.status.traffic.upstreamSaved) }}</div>
                    <div>流式响应 {{ bytes(row.status.traffic.streamSaved) }}</div>
                    <div>自 {{ new Date(row.status.traffic.startedAt).toLocaleString() }} 起</div>
                  </div>
                </HoverCardContent>
              </HoverCard>
              <span v-else>—</span>
            </TableCell>
            <TableCell class="tabular-nums" :class="{ 'text-amber-600': row.status.pending }">
              {{ row.status.pending ?? '未知' }}
            </TableCell>
            <TableCell class="max-w-64 whitespace-normal">
              <span v-if="row.allChannels">全部符合条件的渠道（{{ options.length }}）</span>
              <span v-else>{{ Object.keys(row.channels ?? {}).map(id => names.get(id) || '渠道不可用').join('、') }}</span>
            </TableCell>
            <TableCell class="text-right">
              <Button variant="ghost" size="icon" aria-label="编辑节点" @click="edit(row)">
                <Pencil />
              </Button>
              <Button variant="ghost" size="icon" class="text-destructive" aria-label="删除节点" @click="confirmRemove(row)">
                <Trash2 />
              </Button>
            </TableCell>
          </TableRow>
          <TableRow v-if="!data.items.length">
            <TableCell colspan="10" class="h-28 text-center text-muted-foreground">
              {{ loading ? '正在探测节点…' : '暂无边缘节点' }}
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>
    <p class="text-xs text-muted-foreground">
      QUIC 显示平滑 RTT，HTTP/2 和 WS 每 10 秒测量一次。网速为整个容器最近 5 秒平均值，含其他站点及内网流量。展开净节省可查看本次启动以来本站各段 Gzip 正文差额（不含协议开销），负值表示压缩后增大。
    </p>
    <p class="text-xs text-muted-foreground">
      停用会隐藏 API 入口并停止新委派，已有补单仍可上报。旧版节点未上报队列时显示“未知”。
    </p>
    <Dialog v-model:open="open">
      <DialogContent class="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{{ current ? '编辑节点' : '添加节点' }}</DialogTitle>
          <DialogDescription>仅添加可信服务器。节点可接触用户请求和所选渠道的上游凭据。</DialogDescription>
        </DialogHeader>
        <form class="space-y-4" @submit.prevent="save()">
          <FormField label="节点 ID" for="node-id" hint="与 Edge 的 OMNIGATE_NODE_ID 一致，保存后不可修改。">
            <Input id="node-id" v-model.trim="form.id" :disabled="!!current" placeholder="shanghai-01" required />
          </FormField>
          <FormField label="API Base URL" for="node-url">
            <Input id="node-url" v-model.trim="form.baseUrl" type="url" placeholder="https://gate-cn.example.com/b/v1" required />
          </FormField>
          <div class="grid gap-3 sm:grid-cols-2">
            <FormField label="传输协议" for="node-transport">
              <Select v-model="form.transport">
                <SelectTrigger id="node-transport" class="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="auto">
                    自动
                  </SelectItem>
                  <SelectItem value="quic">
                    仅 QUIC
                  </SelectItem>
                  <SelectItem value="h2">
                    仅 HTTP/2
                  </SelectItem>
                  <SelectItem value="ws">
                    仅 WebSocket
                  </SelectItem>
                </SelectContent>
              </Select>
            </FormField>
            <FormField v-if="['auto', 'quic'].includes(form.transport)" label="Edge 公网 UDP 端口" for="node-udp">
              <Input id="node-udp" v-model="form.udpPort" type="number" min="1" max="65535" :required="form.transport === 'quic'" placeholder="留空关闭 QUIC" />
            </FormField>
          </div>
          <p class="text-xs text-muted-foreground">
            {{ form.transport === 'auto' ? '填入 UDP 端口后优先使用 QUIC，连接不可用时回退到 HTTP/2 或 WebSocket。' : '固定协议不可用时请求将失败。建议先用自动模式验证连接。' }}
          </p>
          <FormField label="节点密钥" for="node-secret" hint="与 OMNIGATE_EDGE_SECRET 一致。生成后请先复制，保存后无法查看。">
            <div class="flex gap-2">
              <Input id="node-secret" v-model="form.secret" type="password" autocomplete="new-password" :required="!current" :placeholder="current ? '留空保留原密钥' : '至少 32 位'" />
              <Button type="button" variant="outline" @click="generate">
                生成
              </Button>
              <CopyButton v-if="form.secret" :value="form.secret" label="复制密钥" />
            </div>
          </FormField>
          <FormField label="授权渠道" hint="留空允许全部符合条件的渠道，选择后仅允许所选渠道。私有渠道还需所有者开启直连。签名 Hook 和自定义协议仍由主站执行。">
            <MultiSelect v-model="form.channelIds" :options="options" :max-visible-tags="5" placeholder="搜索渠道名称或域名" :empty-label="`全部符合条件的渠道（${options.length}）`" />
          </FormField>
          <p v-if="!form.channelIds.length" class="text-sm text-amber-600">
            包括今后新增的渠道。节点可接触请求正文和上游凭据。
          </p>
          <p v-if="data.channels.some(c => c.host.startsWith('http://') && (!form.channelIds.length || form.channelIds.includes(c.id)))" class="text-sm text-amber-600">
            已包含 HTTP 渠道，节点到上游的请求正文和凭据将明文传输。
          </p>
          <p v-if="changed.length" class="text-sm text-amber-600">
            原授权的渠道已失效或上游地址有变化，请核对后重新选择。
          </p>
          <label class="flex items-center gap-2 text-sm"><Switch v-model="form.enabled" />启用节点，在线后在 API Keys 展示</label>
          <DialogFooter>
            <Button type="button" variant="outline" @click="open = false">
              取消
            </Button>
            <Button type="submit" :disabled="saving">
              {{ form.channelIds.length ? '保存' : '保存并授权全部渠道' }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
    <ConfirmDialog v-model:open="removing" title="删除边缘节点" :description="`删除 ${current?.id} 后将拒绝该节点的补单。当前待补结算数量为 ${current?.status.pending ?? '未知'}，请先停用并确认队列已清空。`" destructive :loading="saving" :confirm-disabled="!!current?.status.pending" @confirm="save(true)" />
  </div>
</template>
