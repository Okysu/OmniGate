<script setup lang="ts">
import { ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { ArrowLeft, Package, Wallet } from '@lucide/vue'
import Disclosure from '@/components/Disclosure.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { errorMessage } from '@/lib/api'
import { enrollmentApi, type JoinBenefits, type JoinForm } from '@/lib/groupEnrollment'
import { loginLocation } from '@/lib/paths'
import { formatDuration, ruleSummary } from '@/lib/quota'
import { useCurrency } from '@/composables/useCurrency'
import { useAuthStore } from '@/stores/auth'
const route = useRoute()
const auth = useAuthStore()
const { money } = useCurrency()
const benefits = ref<JoinBenefits>()
const form = ref<JoinForm>()
const answers = ref<Record<string,string>>({})
const error = ref('')
const busy = ref(false)
watch([() => String(route.params.id), () => auth.isAuthenticated], async ([id, signedIn], _, onCleanup) => {
  let active = true
  onCleanup(() => { active = false })
  benefits.value = undefined
  form.value = undefined
  answers.value = {}
  error.value = ''
  try {
    const data = await enrollmentApi.benefits(id)
    if (!active) return
    benefits.value = data
    if (signedIn) {
      const detail = await enrollmentApi.form(id)
      if (active) form.value = detail
    }
  } catch (e) { if (active) error.value = errorMessage(e) }
}, { immediate: true })
async function submit() {
  if (!form.value || busy.value) return
  busy.value = true
  error.value = ''
  const current = form.value
  try {
    await enrollmentApi.apply(String(route.params.id), answers.value, current.version)
    if (form.value === current) current.status = 'pending'
  } catch (e) { if (form.value === current) error.value = errorMessage(e) }
  finally { busy.value = false }
}
</script>
<template>
  <main class="mx-auto min-h-screen max-w-5xl px-5 py-6 sm:px-8 sm:py-10">
    <Button as-child variant="outline" size="sm" class="mb-10 rounded-full px-4">
      <RouterLink :to="auth.isAuthenticated ? '/console/benefits' : '/'">
        <ArrowLeft aria-hidden="true" />{{ auth.isAuthenticated ? '返回福利中心' : '返回首页' }}
      </RouterLink>
    </Button>
    <p v-if="error" role="alert" class="mb-6 text-destructive">
      {{ error }}
    </p>
    <p v-if="!benefits && !error" role="status" class="text-muted-foreground">
      正在加载入组信息…
    </p>
    <template v-if="benefits">
      <header class="mb-8">
        <h1 class="text-3xl font-semibold tracking-tight break-words sm:text-4xl">
          加入{{ benefits.name }}
        </h1>
      </header>
      <div class="grid items-start gap-6" :class="{ 'lg:grid-cols-[minmax(0,1fr)_22rem]': benefits.plans.length || Number(benefits.monthlyCredit) > 0 }">
        <section v-if="benefits.plans.length || Number(benefits.monthlyCredit) > 0" aria-labelledby="benefits-heading" class="space-y-4">
          <h2 id="benefits-heading" class="text-xl font-semibold">
            入组福利
          </h2>
          <p class="text-sm text-muted-foreground">
            通过审核后自动发放，每位成员独立使用。
          </p>
          <Card v-for="plan in benefits.plans" :key="plan.name" class="gap-4">
            <CardHeader>
              <CardTitle class="flex items-center gap-2">
                <Package class="size-5" aria-hidden="true" />{{ plan.name }}
              </CardTitle>
              <p class="text-sm text-muted-foreground">
                成员资格有效期间，每 {{ formatDuration(plan.duration) }} 续期
              </p>
            </CardHeader>
            <CardContent class="space-y-4">
              <ul class="space-y-2 text-sm">
                <li v-for="rule in plan.rules" :key="rule.id">
                  {{ ruleSummary(rule, money) }}<span v-if="rule.models?.length" class="text-muted-foreground"> · {{ rule.models.join('、') }}</span>
                </li>
              </ul>
              <Disclosure v-if="plan.models?.length">
                <template #title>
                  查看支持的 {{ plan.models.length }} 个模型
                </template>

                <ul class="mt-3 flex flex-wrap gap-2">
                  <li v-for="model in plan.models" :key="model" class="rounded-md bg-muted px-2 py-1 font-mono text-xs break-all">
                    {{ model }}
                  </li>
                </ul>
              </Disclosure>
              <p v-else class="text-sm text-muted-foreground">
                适用全部模型
              </p>
            </CardContent>
          </Card>
          <Card v-if="Number(benefits.monthlyCredit) > 0">
            <CardHeader>
              <CardTitle class="flex items-center gap-2">
                <Wallet class="size-5" aria-hidden="true" />每月钱包赠金
              </CardTitle>
              <p class="font-semibold tabular-nums">
                {{ money(benefits.monthlyCredit) }}
              </p>
            </CardHeader>
          </Card>
        </section>
        <Card class="w-full max-w-xl">
          <CardHeader><CardTitle>入组申请</CardTitle></CardHeader>
          <CardContent class="space-y-4">
            <Button v-if="!auth.isAuthenticated" as-child>
              <RouterLink :to="loginLocation(route.fullPath)">
                登录并申请
              </RouterLink>
            </Button>
            <p v-else-if="!form && !error" role="status">
              正在加载申请表…
            </p>
            <template v-if="form">
              <p v-if="form.member">
                你已是本组成员，可在<RouterLink to="/console/billing" class="underline underline-offset-4">
                  钱包与订阅
                </RouterLink>查看自己的福利。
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
      </div>
    </template>
  </main>
</template>
