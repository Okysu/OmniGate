<script setup lang="ts">
// Dry run of a plugin route: the upstream request of every candidate channel,
// computed by the gateway without sending anything.
import type { GatewayRoute, RouteDryRunResult } from '@/lib/types'
import { computed, reactive, ref, watch } from 'vue'
import FormField from '@/components/FormField.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { errorMessage } from '@/lib/api'
import { settingsApi } from '@/lib/endpoints'

const props = defineProps<{ routes: GatewayRoute[] }>()
const open = defineModel<boolean>('open', { required: true })

const form = reactive({ route: '', path: '', body: '' })
const bodyError = ref('')
const error = ref('')
const running = ref(false)
const result = ref<RouteDryRunResult | null>(null)

const routeKey = (r: GatewayRoute) => `${r.method} ${r.path}`
const method = computed(() => form.route.split(' ')[0] ?? '')

watch(open, (v) => {
  if (v && !props.routes.some(r => routeKey(r) === form.route))
    form.route = props.routes[0] ? routeKey(props.routes[0]) : ''
}, { immediate: true })
watch(() => form.route, (k) => {
  form.path = k.slice(k.indexOf(' ') + 1)
  form.body = k.startsWith('POST ') ? '{\n  "model": "",\n  "prompt": "你好"\n}' : ''
  result.value = null
  error.value = bodyError.value = ''
})

async function submit() {
  bodyError.value = error.value = ''
  let body: unknown
  if (method.value === 'POST' && form.body.trim()) {
    try {
      body = JSON.parse(form.body)
    }
    catch {
      bodyError.value = '请输入有效的 JSON'
      return
    }
  }
  running.value = true
  result.value = null
  try {
    result.value = await settingsApi.dryRunRoute({ method: method.value, path: form.path.trim(), body })
  }
  catch (err) {
    error.value = errorMessage(err)
  }
  finally {
    running.value = false
  }
}

const pretty = (v: unknown) => JSON.stringify(v, null, 2)
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="max-h-[90svh] overflow-y-auto sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>试运行插件路由</DialogTitle>
        <DialogDescription>
          查看网关会向上游发送什么。不会联系上游，不计费，也不写请求日志。
        </DialogDescription>
      </DialogHeader>
      <form id="route-dry-run" class="space-y-4" novalidate @submit.prevent="submit">
        <FormField label="地址" for="dry-route">
          <Select v-model="form.route">
            <SelectTrigger id="dry-route" class="w-full font-mono text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="r in routes" :key="routeKey(r)" :value="routeKey(r)" class="font-mono text-xs">
                {{ routeKey(r) }}
              </SelectItem>
            </SelectContent>
          </Select>
        </FormField>
        <FormField label="请求路径" for="dry-path" hint="把 {参数} 换成实际值，可以带查询参数。">
          <Input id="dry-path" v-model="form.path" class="font-mono text-xs" autocomplete="off" spellcheck="false" />
        </FormField>
        <FormField v-if="method === 'POST'" label="请求体（JSON）" for="dry-body" :error="bodyError">
          <Textarea id="dry-body" v-model="form.body" rows="6" class="font-mono text-xs" spellcheck="false" :aria-invalid="!!bodyError" />
        </FormField>
      </form>

      <p v-if="error" role="alert" class="text-sm text-destructive">
        {{ error }}
      </p>
      <section v-if="result" aria-label="试运行结果" class="space-y-4 text-sm" data-testid="dry-run-result">
        <p v-if="!result.enabled" class="text-muted-foreground">
          插件路由当前关闭，实际请求会返回 404。
        </p>
        <dl class="grid grid-cols-[6rem_1fr] gap-x-4 gap-y-1.5">
          <dt class="text-muted-foreground">
            模型
          </dt>
          <dd class="font-mono text-xs leading-5 break-all">
            {{ result.model || '—' }}
          </dd>
          <dt class="text-muted-foreground">
            流式
          </dt>
          <dd>{{ result.stream ? '是' : '否' }}</dd>
          <template v-if="result.controlText !== null">
            <dt class="text-muted-foreground">
              管控文本
            </dt>
            <dd class="break-words whitespace-pre-wrap">
              {{ result.controlText || '未提取到文本' }}
            </dd>
          </template>
        </dl>
        <p v-if="!result.candidates.length" class="text-muted-foreground">
          没有可用的渠道。
        </p>
        <article v-for="(c, i) in result.candidates" :key="c.channelId" class="space-y-2 rounded-lg border p-3">
          <header class="flex flex-wrap items-center gap-2">
            <span class="font-medium">{{ i + 1 }}. {{ c.channelName }}</span>
            <span class="text-xs text-muted-foreground">{{ c.plugin }} {{ c.pluginVersion }}</span>
            <Badge v-if="c.breaker !== 'closed'" variant="outline">
              {{ c.breaker === 'open' ? '熔断中' : '熔断恢复中' }}
            </Badge>
          </header>
          <p v-if="c.error" class="text-destructive">
            {{ c.error }}
          </p>
          <template v-else>
            <p class="font-mono text-xs break-all">
              {{ c.method }} {{ c.url }}
            </p>
            <pre class="overflow-x-auto rounded-md bg-muted p-2 text-xs">{{ pretty(c.headers) }}</pre>
            <pre v-if="c.body !== null && c.body !== undefined" class="max-h-64 overflow-auto rounded-md bg-muted p-2 text-xs">{{ pretty(c.body) }}</pre>
          </template>
          <pre v-if="c.logs.length" aria-label="插件日志" class="overflow-x-auto text-xs text-muted-foreground">{{ c.logs.map(l => `[${l.level}] ${l.message}`).join('\n') }}</pre>
        </article>
      </section>

      <DialogFooter>
        <Button type="submit" form="route-dry-run" :disabled="running || !form.route">
          {{ running ? '运行中…' : '试运行' }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
