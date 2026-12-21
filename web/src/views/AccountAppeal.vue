<script setup lang="ts">
import type { AppealForm, AppealState } from '@/lib/appeal'
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { errorMessage } from '@/lib/api'
import { appealApi, appealFields, appealLabels } from '@/lib/appeal'

const emit = defineEmits<{ status: [status: AppealState['status']] }>()
const state = ref<AppealState>()
const open = ref(false)
const busy = ref(false)
const error = ref('')
const form = reactive<AppealForm>({ purpose: '', client: '', context: '', explanation: '', authorization: '', remediation: '', confirmed: false })
const valid = computed(() => form.confirmed && appealFields.every(f => [...form[f.key].trim()].length >= f.min))
let timer: ReturnType<typeof setTimeout>
let stopped = false
async function refresh() {
  clearTimeout(timer)
  try {
    state.value = await appealApi.state()
    emit('status', state.value.status)
    error.value = ''
    if (!stopped && ['pending', 'processing'].includes(state.value.status))
      timer = setTimeout(refresh, 5000)
  }
  catch (err) {
    error.value = errorMessage(err)
  }
}
async function submit() {
  if (!valid.value || busy.value || !state.value?.caseId) return
  busy.value = true
  error.value = ''
  try {
    state.value = await appealApi.submit(state.value.caseId, form)
    open.value = false
    await refresh()
  }
  catch (err) {
    error.value = errorMessage(err)
    // A lost HTTP response may still have committed the one allowed submission.
    try {
      const current = await appealApi.state()
      if (current.status !== 'available') {
        open.value = false
        await refresh()
      }
    }
    catch { /* Keep the original error and draft. */ }
  }
  finally { busy.value = false }
}
onMounted(refresh)
onUnmounted(() => { stopped = true; clearTimeout(timer) })
</script>

<template>
  <div class="space-y-2 pt-2">
    <Button v-if="state?.status === 'available'" size="sm" variant="outline" @click="open = true">
      提交申诉
    </Button>
    <div v-else-if="state" class="flex flex-wrap items-center gap-2" role="status">
      <span>{{ appealLabels[state.status] }}</span>
      <Button v-if="state.status === 'manual'" size="sm" variant="outline" @click="refresh">
        刷新进度
      </Button>
    </div>
    <p v-if="error && !open" class="text-xs">
      {{ error }}
    </p>
    <Dialog v-model:open="open">
      <DialogContent class="max-h-[90svh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>账号封禁申诉</DialogTitle>
          <DialogDescription>每次封禁只能提交一次，提交后无法修改。平台将结合管控记录进行模型复核，必要时由管理员处理。请勿填写密码、密钥或第三方隐私。</DialogDescription>
        </DialogHeader>
        <form class="space-y-4" @submit.prevent="submit">
          <div v-for="f in appealFields" :key="f.key" class="space-y-1.5">
            <label :for="'appeal-' + f.key" class="text-sm font-medium">{{ f.label }}{{ f.min ? '' : '（选填）' }}</label>
            <Input v-if="f.max <= 160" :id="'appeal-' + f.key" v-model="form[f.key]" :maxlength="f.max" :placeholder="f.hint" required />
            <Textarea v-else :id="'appeal-' + f.key" v-model="form[f.key]" :maxlength="f.max" :placeholder="f.hint" :required="!!f.min" rows="3" />
          </div>
          <div class="flex items-start gap-2">
            <Checkbox id="appeal-confirm" v-model="form.confirmed" />
            <label for="appeal-confirm" class="text-sm">我确认以上内容真实，并知晓提交后无法再次申诉本次封禁。</label>
          </div>
          <p v-if="error" role="alert" class="text-destructive text-sm">
            {{ error }}
          </p>
          <Button type="submit" class="w-full" :disabled="!valid || busy">
            {{ busy ? '提交中…' : '确认提交申诉' }}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  </div>
</template>
