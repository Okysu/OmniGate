<script setup lang="ts">
import type { Plan, UserGroup } from '@/lib/types'
import { computed, onMounted, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { useRouter } from 'vue-router'
import { Layers, Unlink } from '@lucide/vue'
import UserPicker from '@/components/UserPicker.vue'
import { Dialog, DialogScrollContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { fetchAllPlans } from '@/lib/endpoints'
import { errorMessage } from '@/lib/api'
import { enrollmentApi, type GroupForm, type PlanImpact } from '@/lib/groupEnrollment'
const props = defineProps<{ group: UserGroup }>()
const open = defineModel<boolean>('open',{required:true})
const router = useRouter()
const form = ref<GroupForm>()
const reviewers = ref<string[]>([])
const plans = ref<Plan[]>([])
const linked = ref<string[]>([])
const monthlyCredit = ref('0')
const savedCredit = ref('0')
const planId = ref('')
const adopt = ref(false)
const impact = ref<PlanImpact>()
const error = ref('')
const busy = ref(false)
const published = ref(false)
const plan = computed(() => plans.value.find(p => p.id === planId.value))
const attaching = computed(() => !linked.value.includes(planId.value))
const availablePlans = computed(() => plans.value.filter(p => !linked.value.includes(p.id)))
const canAdopt = computed(() => attaching.value && !!plan.value)
const kinds = { text:'短文本', textarea:'长文本', digits:'纯数字（保留前导零）', email:'邮箱', select:'下拉单选' }
const href = new URL(router.resolve({name:'group-join',params:{id:props.group.id}}).href,window.location.origin).href
async function load() {
  const [settings,catalog] = await Promise.all([enrollmentApi.settings(props.group.id), fetchAllPlans()])
  form.value = settings.form
  reviewers.value = settings.form.reviewerIds ?? (settings.form.reviewerId ? [settings.form.reviewerId] : [])
  published.value = settings.form.enabled
  linked.value = settings.plans
  savedCredit.value = settings.monthlyCredit
  monthlyCredit.value = settings.monthlyCredit
  plans.value = catalog.filter(p => p.status === 'active' || settings.plans.includes(p.id))
}
async function run(fn:()=>Promise<void>) {
  if(busy.value) return
  busy.value = true
  error.value = ''
  try { await fn() } catch(e) { error.value = errorMessage(e) } finally { busy.value=false }
}
onMounted(() => run(load))
watch([planId,adopt],()=>{impact.value=undefined}, {flush:'sync'})
function addField() {
  form.value?.fields.push({key:'f_'+crypto.randomUUID().replaceAll('-',''),label:'',kind:'text',required:true,unique:false})
}
async function copyLink() {
  await navigator.clipboard.writeText(href)
  toast.success('链接已复制')
}
async function save() {
  if(!form.value) return
  form.value.reviewerId = reviewers.value[0] ?? null
  form.value.reviewerIds = reviewers.value
  await enrollmentApi.save(props.group.id,form.value)
  const settings = await enrollmentApi.settings(props.group.id)
  form.value = settings.form
  published.value = settings.form.enabled
  toast.success('入组设置已保存')
}
async function updatePlan(preview:boolean) {
  const result = await enrollmentApi.plan(props.group.id,planId.value,attaching.value,canAdopt.value && adopt.value,preview)
  if(preview){impact.value=result;return}
  linked.value=attaching.value ? [...linked.value, planId.value] : linked.value.filter(id => id !== planId.value)
  planId.value=''
  adopt.value=false
  impact.value=undefined
  toast.success('组福利已更新')
}
async function previewRemoval(id:string) {
  planId.value=id
  adopt.value=false
  await updatePlan(true)
}
async function saveCredit() {
  const result = await enrollmentApi.credit(props.group.id, monthlyCredit.value, savedCredit.value)
  savedCredit.value = result.monthlyCredit
  monthlyCredit.value = result.monthlyCredit
  toast.success('每月赠金已保存')
}
</script>
<template>
  <Dialog v-model:open="open">
    <DialogScrollContent class="sm:max-w-2xl">
      <DialogHeader><DialogTitle>{{ group.name }} · 入组与福利</DialogTitle><DialogDescription>管理入组申请、成员订阅和每月赠金。</DialogDescription></DialogHeader>
      <p v-if="error" role="alert" class="text-destructive">
        {{ error }}
      </p>
      <template v-if="form">
        <section class="space-y-4">
          <h3 class="font-semibold">
            专属注册链接
          </h3>
          <div class="flex items-center gap-2">
            <Switch id="enable-form" v-model="form.enabled" :disabled="group.isDefault" /><Label for="enable-form">开放入组申请</Label>
          </div>
          <div v-if="published" class="flex gap-2">
            <Input :model-value="href" readonly aria-label="专属注册链接" /><Button variant="outline" @click="run(copyLink)">
              复制
            </Button>
          </div>
          <Label>本组审核员（可多选）</Label><UserPicker v-model="reviewers" multiple />
          <div v-for="(f,i) in form.fields" :key="f.key" class="space-y-3 rounded-lg border p-4">
            <div class="flex items-end gap-2">
              <div class="flex-1 space-y-2">
                <Label :for="f.key">字段名称</Label><Input :id="f.key" v-model="f.label" maxlength="80" />
              </div><Button variant="ghost" @click="form.fields.splice(i,1)">
                删除字段
              </Button>
            </div>
            <Select v-model="f.kind">
              <SelectTrigger aria-label="字段类型">
                <SelectValue />
              </SelectTrigger><SelectContent>
                <SelectItem v-for="(name,kind) in kinds" :key="kind" :value="kind">
                  {{ name }}
                </SelectItem>
              </SelectContent>
            </Select>
            <template v-if="f.kind === 'select'">
              <Label :for="f.key+'options'">可选项（每行一项）</Label><Textarea :id="f.key+'options'" :model-value="(f.options || []).join('\n')" @update:model-value="v => f.options=String(v).split('\n')" />
            </template>
            <Label :for="f.key+'pattern'">校验正则（可选，整段匹配）</Label><Input :id="f.key+'pattern'" v-model="f.pattern" placeholder="例如 [A-Z]{2}[0-9]{4}" maxlength="500" />
            <Label :for="f.key+'hint'">填写提示</Label><Input :id="f.key+'hint'" v-model="f.hint" maxlength="200" />
            <div class="flex flex-wrap items-center gap-2">
              <Switch :id="f.key+'required'" v-model="f.required" :disabled="f.unique" /><Label :for="f.key+'required'">必填</Label><Switch :id="f.key+'unique'" :model-value="f.unique" @update:model-value="v => { f.unique=v; if(v) f.required=true }" /><Label :for="f.key+'unique'">核验后唯一且固定</Label>
            </div>
          </div>
          <div class="flex flex-wrap gap-2">
            <Button variant="outline" :disabled="form.fields.length>=32" @click="addField">
              添加字段
            </Button><Button :disabled="busy" @click="run(save)">
              保存申请设置
            </Button>
            <Button variant="ghost" as-child>
              <RouterLink :to="{name:'group-review',params:{id:group.id}}">
                查看审核队列
              </RouterLink>
            </Button>
          </div>
        </section>
        <section class="space-y-3 border-t pt-4">
          <h3 class="font-semibold">
            组内订阅
          </h3>
          <p class="text-sm text-muted-foreground">
            可挂载多个套餐。每位成员分别获得每种套餐，各自计算用量和有效期。
          </p>
          <ul v-if="linked.length" class="divide-y rounded-md border px-3">
            <li v-for="id in linked" :key="id" class="flex items-center gap-2 py-2">
              <Layers class="size-4 shrink-0 text-muted-foreground" />
              <span class="min-w-0 flex-1">{{ plans.find(p => p.id === id)?.name ?? id }}</span>
              <Button size="sm" variant="ghost" :disabled="busy" @click="run(() => previewRemoval(id))">
                <Unlink /> 解除
              </Button>
            </li>
          </ul>
          <Select v-if="availablePlans.length" :model-value="attaching ? planId : ''" :disabled="busy" @update:model-value="v => {planId=String(v); adopt=false}">
            <SelectTrigger aria-label="选择福利套餐">
              <SelectValue placeholder="选择要添加的套餐" />
            </SelectTrigger><SelectContent>
              <SelectItem v-for="p in availablePlans" :key="p.id" :value="p.id">
                {{ p.name }}
              </SelectItem>
            </SelectContent>
          </Select>
          <div v-if="canAdopt" class="flex items-center gap-2">
            <Switch id="adopt" v-model="adopt" :disabled="busy" /><Label for="adopt">接管同款有效的管理员赠送订阅，保留用量和到期时间</Label>
          </div>
          <p v-if="impact" role="status" class="text-sm">
            {{ attaching ? `共 ${impact.members} 位成员，新开 ${impact.created} 份，接管 ${impact.adopted} 份，已有组订阅 ${impact.restored} 份。` : `将为本组解除「${plan?.name ?? planId}」，当前组成员 ${impact.members} 人。` }}
          </p>
          <Button v-if="impact" :variant="attaching ? 'default' : 'destructive'" :disabled="busy" @click="run(() => updatePlan(false))">
            {{ attaching ? '确认挂载' : '确认解除' }}
          </Button>
          <Button v-else-if="planId" variant="outline" :disabled="busy" @click="run(() => updatePlan(true))">
            {{ attaching ? '预览挂载影响' : '预览解除影响' }}
          </Button>
          <Button v-if="impact" variant="ghost" :disabled="busy" @click="planId=''">
            取消
          </Button>
        </section>
        <section class="space-y-3 border-t pt-4">
          <h3 class="font-semibold">
            每月钱包赠金
          </h3>
          <Label for="monthly-credit">每位成员的赠金金额（站内余额）</Label>
          <Input id="monthly-credit" v-model="monthlyCredit" inputmode="decimal" :disabled="busy" />
          <p class="text-sm text-muted-foreground">
            保存后自动发至符合资格的成员钱包，月中入组也可领当月全额。按北京时间每个自然月发一次，已到账金额保留。设为 0 可停止后续发放。
          </p>
          <Button variant="outline" :disabled="busy || monthlyCredit === savedCredit || !monthlyCredit.trim()" @click="run(saveCredit)">
            保存每月赠金
          </Button>
        </section>
      </template>
    </DialogScrollContent>
  </Dialog>
</template>
