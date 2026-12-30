<script setup lang="ts">
import { ref } from 'vue'
import CopyButton from '@/components/CopyButton.vue'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { usageSnippets } from '@/lib/snippets'

const all = usageSnippets(window.location.origin)

const tab = ref('curl')
const snippets = {
  curl: all.curl,
  openai: all.openai,
  anthropic: all.anthropic,
  completionsCurl: all.completionsCurl,
  completionsPython: all.completionsPython,
  imagesCurl: all.imagesCurl,
  imagesPython: all.imagesPython,
  imageEditCurl: all.imageEditCurl,
  transcriptionCurl: all.transcriptionCurl,
  transcriptionPython: all.transcriptionPython,
  speechCurl: all.speechCurl,
  speechPython: all.speechPython,
}
const TABS: { key: keyof typeof snippets, label: string }[] = [
  { key: 'curl', label: 'curl' },
  { key: 'openai', label: 'OpenAI SDK' },
  { key: 'anthropic', label: 'Anthropic SDK' },
  { key: 'completionsCurl', label: 'FIM 补全 · curl' },
  { key: 'completionsPython', label: 'FIM 补全 · Python' },
  { key: 'imagesCurl', label: '图片 · curl' },
  { key: 'imagesPython', label: '图片 · Python' },
  { key: 'imageEditCurl', label: '图片编辑 · curl' },
  { key: 'transcriptionCurl', label: '语音转写 · curl' },
  { key: 'transcriptionPython', label: '语音转写 · Python' },
  { key: 'speechCurl', label: '语音合成 · curl' },
  { key: 'speechPython', label: '语音合成 · Python' },
]
</script>

<template>
  <Card>
    <CardHeader>
      <CardTitle class="text-base">
        使用示例
      </CardTitle>
      <CardDescription>
        兼容 OpenAI 和 Anthropic 接口。把示例里的密钥换成你自己的 Key，模型名见模型广场。
      </CardDescription>
    </CardHeader>
    <CardContent class="space-y-3">
      <Tabs v-model="tab">
        <ScrollArea orientation="horizontal" class="-mx-1 px-1 pb-1">
          <TabsList data-testid="usage-tabs">
            <TabsTrigger v-for="t in TABS" :key="t.key" :value="t.key" class="flex-none">
              {{ t.label }}
            </TabsTrigger>
          </TabsList>
        </ScrollArea>
        <TabsContent v-for="(code, key) in snippets" :key="key" :value="key">
          <div class="bg-muted/50 relative rounded-lg border">
            <CopyButton :value="code" class="absolute top-2 right-2 z-10" label="复制代码" />
            <ScrollArea orientation="horizontal" class="w-full">
              <pre class="p-3 pr-10 font-mono text-xs leading-relaxed"><code>{{ code }}</code></pre>
            </ScrollArea>
          </div>
        </TabsContent>
      </Tabs>
    </CardContent>
  </Card>
</template>
