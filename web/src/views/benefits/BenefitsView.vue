<script setup lang="ts">
import { linked, pageApi, type RecordPage } from '@/lib/benefitPages'
import { computed, onMounted, ref } from 'vue'
import { benefitsApi, type PublicCampaign } from '@/lib/benefits'
import { errorMessage } from '@/lib/api'
import { useAuthStore } from '@/stores/auth'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Award, RefreshCw } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import CampaignManager from './CampaignManager.vue'
import CampaignCard from './CampaignCard.vue'
import PageHeader from '@/components/PageHeader.vue'
import LotteryCard from './LotteryCard.vue'
import TopicArt from './TopicArt.vue'
import { enrollmentApi } from '@/lib/groupEnrollment'
const assignments = ref<{ id: string, name: string }[]>([])
onMounted(async () => { try { assignments.value = await enrollmentApi.assignments() } catch (err) { error.value = errorMessage(err) } })
const auth = useAuthStore()
const pages = ref<RecordPage[]>([])
const hidden = computed(()=>new Set(pages.value.filter(r=>r.page.hideChildren).flatMap(r=>linked(r.page))))
const campaigns = ref<PublicCampaign[]>([])
const error = ref('')
const managerOpen = ref(false)
const startWithCreate = ref(false)
const filter = ref('all')
const status = ref<Awaited<ReturnType<typeof benefitsApi.claims>>>()
const busy = ref(false)
const tabs = [{ id: 'all', title: '全部活动' }, { id: 'eligible', title: '已达标' }, { id: 'claimed', title: '已领取' }]
const visible = computed(() => campaigns.value.filter(c => {
  if (filter.value === 'eligible') return status.value?.available?.[c.id]
  if (filter.value === 'claimed') return status.value?.counts[c.id]
  return !hidden.value.has(c.id)
}))
async function loadCampaigns() {
  busy.value = true
  error.value = ''
  try {
    pages.value = (await pageApi.list().catch(()=>({items:[]}))).items
    campaigns.value = (await benefitsApi.list()).items
    status.value = await benefitsApi.claims()
  }
  catch (err) { error.value = errorMessage(err) }
  finally { busy.value = false }
}
onMounted(loadCampaigns)
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="活动中心">
      <template #actions>
        <Button v-for="group in assignments" :key="group.id" as-child variant="outline">
          <RouterLink :to="{ name: 'group-review', params: { id: group.id } }">
            审核「{{ group.name }}」入组申请
          </RouterLink>
        </Button>
        <template v-if="auth.can('billing.manage')">
          <Button variant="outline" as-child>
            <RouterLink to="/console/benefits/pages">
              专题页面
            </RouterLink>
          </Button>
          <Button variant="outline" @click="startWithCreate = false; managerOpen = true">
            管理活动
          </Button><Button @click="startWithCreate = true; managerOpen = true">
            新建活动
          </Button>
        </template>
      </template>
    </PageHeader>
    <p v-if="error" role="alert" class="text-destructive">
      {{ error }}
    </p>
    <div v-if="status?.badges?.length" class="flex flex-wrap items-center gap-2">
      <span class="text-muted-foreground text-sm">我的徽章</span>
      <Badge v-for="badge in status.badges" :key="badge" variant="secondary">
        <Award class="size-4" />{{ badge }}
      </Badge>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <Tabs v-model="filter">
        <TabsList>
          <TabsTrigger v-for="tab in tabs" :key="tab.id" :value="tab.id">
            {{ tab.title }}
          </TabsTrigger>
        </TabsList>
      </Tabs>
      <Button variant="ghost" size="sm" :disabled="busy" @click="loadCampaigns">
        <RefreshCw :class="{ 'animate-spin': busy }" />刷新
      </Button>
    </div>
    <div v-if="pages.length && filter === 'all'" class="grid gap-4 md:grid-cols-2">
      <RouterLink v-for="r in pages" :key="r.slug" :to="'/events/'+r.slug" class="relative isolate flex min-h-52 flex-col justify-end overflow-hidden rounded-xl p-6 text-white">
        <TopicArt :banner="r.page.banner" :cover="r.page.cover" :color="r.page.color" :focus="r.page.focus" class="-z-20" />
        <div class="absolute inset-0 -z-10 bg-gradient-to-r from-black/70 via-black/35 to-transparent" />
        <span v-if="r.page.badge" class="mb-auto text-sm">{{ r.page.badge }}</span>
        <h2 class="max-w-[70%] text-2xl font-semibold tracking-tight">
          {{ r.page.title }}
        </h2><p class="mt-1.5 max-w-[70%] text-sm leading-6">
          {{ r.page.summary }}
        </p>
      </RouterLink>
    </div>
    <div v-if="visible.length" class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
      <CampaignCard v-for="campaign in visible" :key="campaign.id" :campaign="campaign" :claimed="status?.counts[campaign.id]" :available="status?.available?.[campaign.id]" />
    </div>
    <p v-else-if="!error && (!pages.length || filter!=='all')" class="text-muted-foreground rounded-xl border border-dashed p-8 text-center text-sm">
      {{ busy ? '加载中…' : filter === 'eligible' ? '暂无已达标的触发活动，普通福利可在全部活动中查看。' : '暂无相关活动' }}
    </p>
    <LotteryCard v-show="filter === 'all'" />
    <CampaignManager v-if="auth.can('billing.manage')" v-model:open="managerOpen" :start-with-create="startWithCreate" @saved="loadCampaigns" />
  </div>
</template>
