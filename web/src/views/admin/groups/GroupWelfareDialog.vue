<script setup lang="ts">
import type { Plan, UserGroup } from '@/lib/types'
import { computed, onMounted, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { useRouter } from 'vue-router'
import { Copy, Gift, Layers, Plus, Save, Trash2, Unlink, UserPlus } from '@lucide/vue'
import { useCurrency } from '@/composables/useCurrency'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'
import { Badge } from '@/components/ui/badge'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import UnitInput from '@/components/UnitInput.vue'
import EmptyState from '@/components/EmptyState.vue'
import FormField from '@/components/FormField.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SectionTabs from '@/components/settings/SectionTabs.vue'
import type { SectionTab } from '@/components/settings/SectionTabs.vue'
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
const { currency } = useCurrency()
const tab = ref<'enroll' | 'plans' | 'credit'>('enroll')
const tabs: SectionTab<'enroll' | 'plans' | 'credit'>[] = [
  { value: 'enroll', label: '入组申请', icon: UserPlus },
  { value: 'plans', label: '组内订阅', icon: Layers },
  { value: 'credit', label: '每月赠金', icon: Gift },
]
const openField = ref('')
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
  const key = 'f_' + crypto.randomUUID().replaceAll('-', '')
  openField.value = key
  form.value?.fields.push({key,label:'',kind:'text',required:true,unique:false})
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
      <SectionTabs v-if="form" v-model="tab" :sections="tabs" :side="false" label="入组与福利">
        <template #enroll>
          <SettingGroup title="专属注册链接">
            <SettingRow layout="switch" label="开放入组申请" for="enable-form" description="开放后，用户可通过专属链接填写资料申请加入。">
              <Switch id="enable-form" v-model="form.enabled" :disabled="group.isDefault" />
            </SettingRow>
            <SettingRow v-if="published" layout="stacked" label="链接">
              <InputGroup>
                <InputGroupInput :model-value="href" readonly class="font-mono text-xs" aria-label="专属注册链接" />
                <InputGroupAddon align="inline-end">
                  <InputGroupButton @click="run(copyLink)">
                    <Copy />
                    复制
                  </InputGroupButton>
                </InputGroupAddon>
              </InputGroup>
            </SettingRow>
            <SettingRow layout="stacked" label="本组审核员" description="可多选，负责审核本组的申请。">
              <UserPicker v-model="reviewers" multiple />
            </SettingRow>
          </SettingGroup>
          <SettingGroup title="申请资料" description="申请人需要填写的字段，最多 32 个。">
            <EmptyState v-if="!form.fields.length" title="没有字段" description="申请人无需填写资料即可提交。" />
            <Accordion v-else v-model="openField" type="single" collapsible>
              <AccordionItem v-for="(f, i) in form.fields" :key="f.key" :value="f.key" class="px-6">
                <AccordionTrigger class="items-center hover:no-underline">
                  <span class="flex min-w-0 flex-1 flex-wrap items-center gap-2">
                    <span class="truncate" :class="f.label ? '' : 'text-muted-foreground'">{{ f.label || '未命名字段' }}</span>
                    <Badge variant="outline" class="font-normal">{{ kinds[f.kind] }}</Badge>
                    <Badge v-if="f.required" variant="secondary">必填</Badge>
                    <Badge v-if="f.unique" variant="secondary">唯一</Badge>
                  </span>
                </AccordionTrigger>
                <AccordionContent class="space-y-4 pb-5">
                  <div class="grid gap-4 sm:grid-cols-2">
                    <FormField label="字段名称" :for="f.key">
                      <Input :id="f.key" v-model="f.label" maxlength="80" />
                    </FormField>
                    <FormField label="类型" :for="`${f.key}kind`">
                      <Select v-model="f.kind">
                        <SelectTrigger :id="`${f.key}kind`" class="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem v-for="(name, kind) in kinds" :key="kind" :value="kind">
                            {{ name }}
                          </SelectItem>
                        </SelectContent>
                      </Select>
                    </FormField>
                    <FormField v-if="f.kind === 'select'" label="可选项" :for="`${f.key}options`" hint="每行一项。" class="sm:col-span-2">
                      <Textarea :id="`${f.key}options`" :model-value="(f.options || []).join('\n')" @update:model-value="v => f.options = String(v).split('\n')" />
                    </FormField>
                    <FormField label="填写提示" :for="`${f.key}hint`">
                      <Input :id="`${f.key}hint`" v-model="f.hint" maxlength="200" />
                    </FormField>
                    <FormField label="校验正则" :for="`${f.key}pattern`" hint="可选，整段匹配。">
                      <Input :id="`${f.key}pattern`" v-model="f.pattern" class="font-mono text-xs" placeholder="例如 [A-Z]{2}[0-9]{4}" maxlength="500" />
                    </FormField>
                  </div>
                  <div class="flex flex-wrap items-center gap-x-6 gap-y-3">
                    <Label class="gap-2"><Switch v-model="f.required" :disabled="f.unique" />必填</Label>
                    <Label class="gap-2"><Switch :model-value="f.unique" @update:model-value="v => { f.unique = v; if (v) f.required = true }" />核验后唯一且固定</Label>
                    <Button type="button" variant="ghost" size="sm" class="text-destructive hover:text-destructive ml-auto" @click="form.fields.splice(i, 1)">
                      <Trash2 />
                      删除字段
                    </Button>
                  </div>
                </AccordionContent>
              </AccordionItem>
            </Accordion>
            <template #footer>
              <Button variant="ghost" size="sm" class="mr-auto" as-child>
                <RouterLink :to="{ name: 'group-review', params: { id: group.id } }">
                  查看审核队列
                </RouterLink>
              </Button>
              <Button variant="outline" size="sm" :disabled="form.fields.length >= 32" @click="addField">
                <Plus />
                添加字段
              </Button>
              <Button size="sm" :disabled="busy" @click="run(save)">
                <Save />
                保存申请设置
              </Button>
            </template>
          </SettingGroup>
        </template>

        <template #plans>
          <SettingGroup title="组内订阅" description="可挂载多个套餐。每位成员分别获得每种套餐，各自计算用量和有效期。">
            <EmptyState v-if="!linked.length" :icon="Layers" title="还没有挂载套餐" description="在下方选择套餐，预览影响后挂载。" />
            <div v-for="id in linked" :key="id" class="flex items-center gap-3 px-6 py-3 text-sm">
              <Layers class="text-muted-foreground size-4 shrink-0" />
              <span class="min-w-0 flex-1 font-medium">{{ plans.find(p => p.id === id)?.name ?? id }}</span>
              <Button size="sm" variant="ghost" :disabled="busy" @click="run(() => previewRemoval(id))">
                <Unlink />
                解除
              </Button>
            </div>
            <SettingRow v-if="availablePlans.length" label="添加套餐" for="welfare-plan">
              <Select :model-value="attaching ? planId : ''" :disabled="busy" @update:model-value="v => { planId = String(v); adopt = false }">
                <SelectTrigger id="welfare-plan" class="w-full">
                  <SelectValue placeholder="选择要添加的套餐" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="p in availablePlans" :key="p.id" :value="p.id">
                    {{ p.name }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </SettingRow>
            <SettingRow v-if="canAdopt" layout="switch" label="接管管理员赠送的同款订阅" for="adopt" description="只接管仍然有效的订阅，保留用量和到期时间。">
              <Switch id="adopt" v-model="adopt" :disabled="busy" />
            </SettingRow>
            <template v-if="planId" #footer>
              <p v-if="impact" role="status" class="mr-auto text-sm">
                {{ attaching ? `共 ${impact.members} 位成员，新开 ${impact.created} 份，接管 ${impact.adopted} 份，已有组订阅 ${impact.restored} 份。` : `将为本组解除「${plan?.name ?? planId}」，当前组成员 ${impact.members} 人。` }}
              </p>
              <Button v-if="impact" size="sm" variant="ghost" :disabled="busy" @click="planId = ''">
                取消
              </Button>
              <Button v-if="impact" size="sm" :variant="attaching ? 'default' : 'destructive'" :disabled="busy" @click="run(() => updatePlan(false))">
                {{ attaching ? '确认挂载' : '确认解除' }}
              </Button>
              <Button v-else size="sm" variant="outline" :disabled="busy" @click="run(() => updatePlan(true))">
                {{ attaching ? '预览挂载影响' : '预览解除影响' }}
              </Button>
            </template>
          </SettingGroup>
        </template>

        <template #credit>
          <SettingGroup title="每月钱包赠金" description="保存后自动发至符合资格的成员钱包，月中入组也可领当月全额。按北京时间每个自然月发一次，已到账金额保留。">
            <SettingRow label="每位成员的赠金金额" for="monthly-credit" description="站内余额。设为 0 可停止后续发放。">
              <UnitInput id="monthly-credit" v-model="monthlyCredit" inputmode="decimal" :prefix="currency?.symbol" :disabled="busy" />
            </SettingRow>
            <template #footer>
              <Button size="sm" :disabled="busy || monthlyCredit === savedCredit || !monthlyCredit.trim()" @click="run(saveCredit)">
                <Save />
                保存每月赠金
              </Button>
            </template>
          </SettingGroup>
        </template>
      </SectionTabs>
    </DialogScrollContent>
  </Dialog>
</template>
