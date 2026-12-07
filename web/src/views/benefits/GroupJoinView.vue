<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { errorMessage } from '@/lib/api'
import { enrollmentApi, type JoinForm } from '@/lib/groupEnrollment'
const route = useRoute()
const form = ref<JoinForm>()
const answers = ref<Record<string,string>>({})
const error = ref('')
const busy = ref(false)
async function load(id: string) {
  form.value = undefined
  answers.value = {}
  error.value = ''
  try {
    const data = await enrollmentApi.form(id)
    if (route.params.id === id) form.value = data
  } catch (e) { error.value = errorMessage(e) }
}
watch(() => String(route.params.id), load, { immediate: true })
async function submit() {
  if (!form.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const current = form.value
    await enrollmentApi.apply(String(route.params.id), answers.value, current.version)
    if (form.value === current) current.status = 'pending'
  } catch (e) { error.value = errorMessage(e) }
  finally { busy.value = false }
}
</script>
<template>
  <Card class="mx-auto max-w-xl">
    <CardHeader><CardTitle>{{ form?.name }} 入组申请</CardTitle></CardHeader>
    <CardContent class="space-y-4">
      <p v-if="error" role="alert" class="text-destructive">
        {{ error }}
      </p>
      <template v-if="form">
        <p v-if="form.member">
          你已是本组成员，可在「钱包与订阅」查看自己的福利。
        </p>
        <p v-else-if="form.status === 'pending'">
          申请已提交，等待本组审核员核验。
        </p>
        <form v-else class="space-y-4" @submit.prevent="submit">
          <p v-if="form.status === 'rejected'">
            上次申请已驳回，你可以核对信息后重新提交。
          </p>
          <p class="text-sm text-muted-foreground">
            审核通过后，你的账号将转入「{{ form.name }}」组，按该组规则使用平台。
          </p>
          <div v-for="f in form.fields" :key="f.key" class="space-y-2">
            <Label :for="'answer-'+f.key">{{ f.label }}{{ f.required ? ' *' : '' }}</Label>
            <Textarea v-if="f.kind === 'textarea'" :id="'answer-'+f.key" v-model="answers[f.key]" :required="f.required" maxlength="1024" />
            <Select v-else-if="f.kind === 'select'" v-model="answers[f.key]" :required="f.required">
              <SelectTrigger :id="'answer-'+f.key">
                <SelectValue placeholder="请选择" />
              </SelectTrigger><SelectContent>
                <SelectItem v-for="option in f.options" :key="option" :value="option">
                  {{ option }}
                </SelectItem>
              </SelectContent>
            </Select>
            <Input v-else :id="'answer-'+f.key" v-model="answers[f.key]" :required="f.required" :type="f.kind === 'email' ? 'email' : 'text'" :inputmode="f.kind === 'digits' ? 'numeric' : 'text'" maxlength="1024" />
            <p v-if="f.hint" class="text-sm text-muted-foreground">
              {{ f.hint }}
            </p>
          </div>
          <Button type="submit" :disabled="busy">
            提交申请
          </Button>
        </form>
      </template>
    </CardContent>
  </Card>
</template>
