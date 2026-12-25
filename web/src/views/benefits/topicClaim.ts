import type { InjectionKey, Ref } from 'vue'
import type { PublicCampaign, benefitsApi } from '@/lib/benefits'

export const topicClaimKey: InjectionKey<{
  member: Readonly<Ref<boolean>>
  pending: Ref<string>
  claims: Ref<Awaited<ReturnType<typeof benefitsApi.claims>> | undefined>
  claim: (campaign: PublicCampaign) => Promise<void>
}> = Symbol('topicClaim')
