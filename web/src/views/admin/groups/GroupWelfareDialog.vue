<script setup lang="ts">
import type { Plan, UserGroup } from '@/lib/types'
import { computed, onMounted, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { useRouter } from 'vue-router'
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
const planId = ref('')
const adopt = ref(false)
const impact = ref<PlanImpact>()
const error = ref('')
const busy = ref(false)
const published = ref(false)
const plan = computed(() => plans.value.find(p => p.id === planId.value))
const attaching = computed(() => !linked.value.includes(planId.value))
const canAdopt = computed(() => attaching.value && !!plan.value?.hidden && Number(plan.value.listPrice) === 0)
const kinds = { text:'短文本', textarea:'长文本', digits:'纯数字（保留前导零）', email:'邮箱', select:'下拉单选' }
const href = new URL(router.resolve({name:'group-join',params:{id:props.group.id}}).href,window.location.origin).href
async function load() {
  const [settings,catalog] = await Promise.all([enrollmentApi.settings(props.group.id), fetchAllPlans()])
  form.value = settings.form
  reviewers.value = settings.form.reviewerId ? [settings.form.reviewerId] : []
  published.value = settings.form.enabled
  linked.value = settings.plans
  plans.value = catalog.filter(p => p.status === 'active' || settings.plans.includes(p.id))
}
async function run(fn:()=>Promise<void>) {
  if(busy.value) return
  busy.value = true
  error.value = ''
  try { await fn() } catch(e) { error.value = errorMessage(e) } finally { busy.value=false }
}
onMounted(() => run(load))
watch([planId,adopt],()=>{impact.value=undefined})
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
  await enrollmentApi.save(props.group.id,form.value)
  await load()
  toast.success('入组设置已保存')
}
async function updatePlan(preview:boolean) {
  const result = await enrollmentApi.plan(props.group.id,planId.value,attaching.value,canAdopt.value && adopt.value,preview)
  if(preview){impact.value=result;return}
  linked.value=(await enrollmentApi.settings(props.group.id)).plans
  impact.value=undefined
  toast.success('组福利已更新')
}
</script>
<template>
  <Dialog v-model:open="open">
    <DialogScrollContent class="sm:max-w-2xl">
      <DialogHeader><DialogTitle>{{ group.name }} · 入组与福利</DialogTitle><DialogDescription>配置申请表、审核员与每位成员独立享有的套餐。</DialogDescription></DialogHeader>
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
          <Label>本组审核员</Label><UserPicker v-model="reviewers" :multiple="false" />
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
            已挂载：{{ plans.filter(p => linked.includes(p.id)).map(p => p.name).join('、') || '暂无' }}
          </p>
          <Select v-model="planId" :disabled="busy">
            <SelectTrigger aria-label="选择福利套餐">
              <SelectValue placeholder="选择套餐" />
            </SelectTrigger><SelectContent>
              <SelectItem v-for="p in plans" :key="p.id" :value="p.id">
                {{ p.name }}
              </SelectItem>
            </SelectContent>
          </Select>
          <div v-if="canAdopt" class="flex items-center gap-2">
            <Switch id="adopt" v-model="adopt" :disabled="busy" /><Label for="adopt">接管同款有效的管理员赠送订阅，保留用量和到期时间</Label>
          </div>
          <p v-if="impact" role="status" class="text-sm">
            {{ attaching ? `共 ${impact.members} 位成员，新开 ${impact.created} 份，接管 ${impact.adopted} 份，已有组订阅 ${impact.restored} 份。` : `将为本组解除该套餐，当前组成员 ${impact.members} 人。` }}
          </p>
          <Button v-if="impact" :variant="attaching ? 'default' : 'destructive'" :disabled="busy" @click="run(() => updatePlan(false))">
            {{ attaching ? '确认挂载' : '确认解除' }}
          </Button>
          <Button v-else variant="outline" :disabled="!planId || busy" @click="run(() => updatePlan(true))">
            {{ attaching ? '预览挂载影响' : '预览解除影响' }}
          </Button>
        </section>
      </template>
    </DialogScrollContent>
  </Dialog>
</template>
