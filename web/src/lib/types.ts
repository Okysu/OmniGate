import type { AudienceFilter } from './audience'
// Types mirroring the backend JSON contract (camelCase).

export type Role = 'system_admin' | 'channel_admin' | 'user' | 'auditor'
export type UserStatus = 'active' | 'disabled'
export type RegistrationMode = 'open' | 'restricted' | 'closed'

export interface SystemInfo {
  name: string
  version: string
  currency: { code: string, symbol: string, decimals: number }
  registrationMode: RegistrationMode
  /** Round 5 (system settings); absent on older backends — see `lib/site.ts` for fallbacks. */
  siteName?: string
  announcement?: string
  landingEnabled?: boolean
  docsUrl?: string
  /** `site.publicModelPlaza` (anonymous visitors may open `/models`); absent on older backends → true. */
  publicModelPlaza?: boolean
  /** phase15 §4.1: `billing.referralEnabled` (visible without a session); absent on older backends. */
  referralEnabled?: boolean
}

export interface AuthProvider {
  id: string
  type: 'github' | 'oidc'
  displayName: string
}

export interface AuthProvidersResponse {
  providers: AuthProvider[]
}

export interface UserIdentity {
  provider: string
  login: string | null
  email: string | null
}

export interface User {
  id: string
  displayName: string
  email: string | null
  avatarUrl: string | null
  role: Role
  status: UserStatus
  /** ISO 8601, UTC */
  createdAt: string
  lastLoginAt: string | null
  version: number
  identities: UserIdentity[]
  /**
   * phase7-api.md §2.1: why / until when the user is disabled. Pinned by the contract for
   * `GET /api/admin/users/{id}`; the list may or may not include them (older backends: absent).
   */
  disabledReason?: string | null
  /** null = permanent; the backend re-enables the user automatically once this passes. */
  disabledUntil?: string | null
  /** phase8 §1.3: the user's group (list and detail); absent on older backends. */
  group?: GroupRef | null
}

export interface MeResponse {
  user: User
  permissions: string[]
  /**
   * phase8 §1.3: own group with multiplier and limits. The contract says "/api/me 返回自己的
   * group" without pinning the nesting; `user.group` with the same shape is accepted too.
   */
  group?: MyGroup | null
}

// ---------------------------------------------------------------------------
// Round 6: user groups, price multipliers, limits (phase8-api.md §1–§2)
// ---------------------------------------------------------------------------

export interface GroupRef {
  id: string
  name: string
}

/** Per-user limits of a group; null = unlimited. Money is a decimal string. */
export interface GroupLimits {
  /** Requests per minute per user (all keys together). */
  rpm: number | null
  /** Requests per day per user (group time zone). */
  rpd: number | null
  /** Platform-channel spend per day (settlement currency). */
  dailySpend: string | null
  monthlySpend: string | null
}

export interface UserGroup {
  id: string
  /** 1–50, unique. */
  name: string
  /** ≤200. */
  description: string
  /** Decimal 0–100; "1" = list price, "0.8" = 20% off, "0" = platform channels free. */
  priceMultiplier: string
  limits: GroupLimits
  /** IANA; day / month boundaries. */
  timezone: string
  /** Group new users join; exactly one. */
  isDefault: boolean
  /** Read-only member count. */
  members: number
  version: number
  createdAt: string
  updatedAt: string
}

export interface UserGroupInput {
  name: string
  description: string
  priceMultiplier: string
  limits: GroupLimits
  timezone: string
  isDefault: boolean
}

export type UserGroupPatch = Partial<UserGroupInput> & { version: number }

/** `/api/me` `group`. */
export interface MyGroup extends GroupRef {
  priceMultiplier: string
  limits: GroupLimits
  timezone?: string
}

export type SpendWindow = 'day' | 'week' | 'month' | 'total'

/** phase8 §2.1: key spend limit (platform-channel charges only). */
export interface SpendLimit {
  amount: string
  window: SpendWindow
}

/** `GET /api/billing/limits` key row. */
export interface KeySpendUsage {
  id: string
  name: string
  spendLimit: SpendLimit | null
  spent: string
  resetsAt: string | null
}

/**
 * `GET /api/billing/limits` (§2.3). The contract writes `group: {...limits}` and
 * `resetsAt: {...}` without pinning the inner fields; see `lib/limits.ts` for the
 * normalisation (both a nested `limits` object and flattened limit fields are accepted).
 */
export interface BillingLimits {
  group: { id?: string, name?: string, priceMultiplier?: string, timezone?: string, limits?: Partial<GroupLimits> } & Partial<GroupLimits>
  usage: {
    rpdUsed: number
    dailySpent: string
    monthlySpent: string
    resetsAt: Record<string, string | null | undefined>
  }
  keys: KeySpendUsage[]
}

export interface Session {
  id: string
  createdAt: string
  lastSeenAt: string
  expiresAt: string
  userAgent: string
  ipPrefix: string
  current: boolean
}

export interface SessionsResponse {
  items: Session[]
}

export interface RevokeOthersResponse {
  revoked: number
}

export interface Paginated<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
}

export interface UserPatch {
  role?: Role
  status?: UserStatus
  /** phase7 §2.1: required (≤200) when disabling. */
  disabledReason?: string
  /** phase7 §2.1: ISO time to re-enable automatically; null = permanent. */
  disabledUntil?: string | null
  version: number
}

// ---------------------------------------------------------------------------
// Round 6 (continued): user management (phase7-api.md §2)
// ---------------------------------------------------------------------------

export interface AdminUserIdentity {
  provider: string
  subject: string
  email: string | null
  createdAt: string
}

export interface AdminUserKey {
  id: string
  name: string
  prefix: string
  status: EnabledStatus | string
  lastUsedAt: string | null
  createdAt: string
}

/** `GET /api/admin/users/{id}` (users.read). */
export interface AdminUserDetail {
  user: User & { disabledReason: string | null, disabledUntil: string | null, lastLoginAt: string | null }
  identities: AdminUserIdentity[]
  wallet: {
    balance: string
    reserved: string
    available?: string
    reservations?: { requestId: string, model: string, amount: string, createdAt: string, expiresAt: string }[]
    hasMoreReservations?: boolean
  } | null
  /** Newest 20. */
  subscriptions: Subscription[]
  keys: AdminUserKey[]
  sessions: { active: number }
  usage30d: { requests: number, charge: string, tokens: number }
  channels: { own: number }
}

export type UserBatchAction = 'disable' | 'enable' | 'logout' | 'set_group'

/** `POST /api/admin/users/batch` body. */
export interface UserBatchInput {
  /** 1–200. */
  ids: string[]
  action: UserBatchAction
  /** Required for `disable` (≤200). */
  reason?: string
  until?: string | null
  /** Required for `set_group` (phase8 §1.3). */
  groupId?: string
}

export interface UserBatchFailure {
  id: string
  code: string
  message: string
}

export interface UserBatchResult {
  succeeded: string[]
  failed: UserBatchFailure[]
}

export interface AuditLog {
  id: string
  actorId: string | null
  actorName: string | null
  action: string
  resourceType: string
  resourceId: string | null
  ipPrefix: string
  metadata: Record<string, unknown>
  createdAt: string
}

// ---------------------------------------------------------------------------
// Phase 1: channels, models & prices, gateway keys, logs & stats, billing.
// Mirrors server/internal/{channel,keys,pricing,requestlog,billing} JSON tags.
// Money is always a decimal string (never a JS number).
// ---------------------------------------------------------------------------

/** `custom`: channel backed by a custom-protocol plugin (phase9 §2). */
export type ChannelType = 'openai' | 'anthropic' | 'custom'
export type ChannelScope = 'private' | 'shared' | 'global'
export type EnabledStatus = 'enabled' | 'disabled'
export type HealthState = 'healthy' | 'degraded' | 'open'
export type MaxTokensField = 'max_tokens' | 'max_completion_tokens'

export type UpstreamProtocol = 'chat' | 'responses'

export interface ModelMapping {
  model: string
  upstreamModel: string
  /** openai channels only: which OpenAI API the upstream model speaks (default chat). */
  upstreamProtocol?: UpstreamProtocol
}

export interface ChannelConfig {
  edgeEnabled?: boolean
  headers?: Record<string, string>
  supportsResponses?: boolean
  /** phase14: openai channels only — the upstream serves legacy `/completions` (FIM via `suffix`). */
  supportsCompletions?: boolean
  gzipRequests?: boolean
  autoCacheControl?: boolean
  timeoutSeconds?: number
  maxTokensField?: MaxTokensField
  /** Exempt from the circuit breaker: requests always reach the channel. */
  alwaysOn?: boolean
  /** Anthropic channels: how the key is sent (absent = auto). */
  authHeader?: AnthropicAuthHeader
  /** How agent tools reach the upstream (absent = automatic). */
  toolCompat?: ToolCompat
}

/** Absent fields are automatic (channel) or inherited (model override). */
export interface ToolPolicy {
  mode?: 'auto' | 'off'
  namespaces?: 'auto' | 'expand' | 'off'
  customTools?: 'auto' | 'expand' | 'off'
  webSearch?: 'auto' | 'drop' | 'reject'
  clientMetadata?: 'auto' | 'drop' | 'off'
}

export interface ToolCompat extends ToolPolicy {
  /** Overrides by logical model name. */
  models?: Record<string, ToolPolicy>
}

/** auto = x-api-key to Anthropic itself, both headers to third parties. */
export type AnthropicAuthHeader = 'auto' | 'x-api-key' | 'bearer' | 'both'

export interface ChannelHealth {
  state: HealthState
  /** The channel is always on (never turned away by the breaker). */
  alwaysOn?: boolean
  consecutiveFailures: number
  lastError: string | null
  lastCheckedAt: string | null
  /** Why the circuit is open: failures | auth (absent unless open / older backends). */
  reason?: string
  /** When an open circuit lets requests through again. */
  retryAt?: string | null
  /** Requests the channel's circuits turned away since the process started. */
  rejectedRequests?: number
  /** Models with their own trouble on this channel (open / paused by a rate limit / recent failures). */
  models?: ChannelModelHealth[]
}

export interface ChannelModelHealth {
  model: string
  state: 'degraded' | 'open' | 'paused'
  reason?: string
  retryAt: string | null
  lastError: string | null
  rejectedRequests: number
}

/** The plugin version a channel is pinned to (Phase 2). */
export interface ChannelPluginRef {
  /** Plugin row id (uuid). */
  id: string
  /** Manifest id, e.g. `community.deepseek`. */
  key: string
  name: string
  version: string
  versionId: string
}

/** Resolved `channel.list.badge` contribution. */
export interface ChannelBadge {
  value: unknown
  format?: UiFormat
  currency?: string
}

/** Reduced view for channels the caller can use but not manage. */
export interface ChannelSummary {
  id: string
  name: string
  type: ChannelType
  scope: ChannelScope
  status: EnabledStatus
  models: ModelMapping[] | null
  health: ChannelHealth
  plugin?: ChannelPluginRef | null
}

/** Full view (owner or `channels.manage`). */
/** phase8 §1.2: share targets (users and / or user groups). */
export interface SharedWith {
  users: string[]
  groups: string[]
}

export interface Channel extends ChannelSummary {
  baseUrl: string
  /** Older backends send a plain user-id list; normalise with `normalizeSharedWith()`. */
  sharedWith: SharedWith | string[] | null
  priority: number
  weight: number
  config: ChannelConfig
  secret: { set: boolean, hint: string | null }
  owner: { id: string, displayName: string }
  version: number
  createdAt: string
  updatedAt: string
  /** Non-secret plugin configuration. */
  pluginConfig?: Record<string, unknown> | null
  /** Write-only plugin secrets (`x-secret` fields): whether set + masked hint. */
  secretFields?: Record<string, SecretState> | null
  badges?: ChannelBadge[] | null
  /** Round 6 (phase6-api.md §5); absent on older backends. */
  alerts?: ChannelAlerts | null
  /**
   * phase5-api.md §5.2: per-recipient invitation status of user shares (owner /
   * `channels.manage` view); absent on older backends.
   */
  shares?: ChannelShare[] | null
}

/** phase5-api.md §5: status of a user-to-user share (groups need no acceptance). */
export type ShareStatus = 'pending' | 'accepted' | 'declined'

/** Owner view of one invited user (phase5-api.md §5.2). */
export interface ChannelShare {
  userId: string
  displayName: string
  status: ShareStatus
  /** Invitation time (updated on re-invite). */
  createdAt: string
  respondedAt: string | null
}

/** A channel shared with the current user (`GET /api/channel-shares`, phase5-api.md §5.3). */
export interface IncomingShare {
  channelId: string
  name: string
  type: ChannelType
  channelStatus: EnabledStatus
  owner: { id: string, displayName: string }
  /** Logical model names only. */
  models: string[]
  /** Declined shares are not listed. */
  status: Exclude<ShareStatus, 'declined'>
  createdAt: string
  respondedAt: string | null
  hosting?: ChannelHosting
}

export interface ChannelHosting {
  userId: string
  prefix: string
  shareBps: number
  version: string
  publicModels: string[] | null
  availableModels?: string[]
}

/** Per-channel alert settings (phase6-api.md §5). */
export interface ChannelAlerts {
  /** Upstream balance threshold (decimal string, in the plugin's balance currency); null = no alert. */
  balanceBelow: string | null
}

export interface SecretState {
  set: boolean
  hint: string | null
}

export type ChannelView = Channel | ChannelSummary

export function isFullChannel(c: ChannelView): c is Channel {
  return 'baseUrl' in c
}

/** Writable fields; the backend rejects unknown keys. */
export interface ChannelInput {
  name?: string
  type?: ChannelType
  baseUrl?: string
  scope?: ChannelScope
  sharedWith?: SharedWith
  status?: EnabledStatus
  priority?: number
  weight?: number
  models?: ModelMapping[]
  config?: ChannelConfig
  apiKey?: string
  version?: number
  /** Approved version of an enabled plugin; `type` follows its `extends`. */
  pluginVersionId?: string
  /** Replaces the whole non-secret plugin config. */
  pluginConfig?: Record<string, unknown>
  /** Write-only `{name: value}`; "" deletes the secret. */
  secrets?: Record<string, string>
  /** Round 6: only sent when it changes (older backends reject unknown keys). */
  alerts?: ChannelAlerts
}

export interface ChannelTestResult {
  ok: boolean
  latencyMs: number
  statusCode: number
  error: string | null
}

export type PriceKind = 'sell' | 'cost'

/** phase8 §3: one time-of-day period of a price version. */
export interface PriceSchedulePeriod {
  /** 0 = Sunday … 6 = Saturday; empty = every day. */
  days: number[]
  /** "HH:MM", inclusive. */
  start: string
  /** "HH:MM", exclusive; may cross midnight (start > end). */
  end: string
  /** Decimal 0–10, applied to every unit price. */
  multiplier: string
}

/**
 * phase10 §1: one context-length tier of a price version, as stored. Applies when the
 * request's prompt tokens (input + cache read + cache write) exceed `aboveInputTokens`;
 * the highest matching tier prices every token component of the whole request. `null`
 * = inherit the base version's field verbatim.
 */
export interface PriceTier {
  aboveInputTokens: number
  inputPerM: string
  outputPerM: string
  cacheReadPerM: string | null
  cacheWritePerM: string | null
  imageInputPerM: string | null
  audioInputPerM: string | null
  audioOutputPerM: string | null
}

/** phase10 §1: a tier in `POST /api/admin/prices` (optional fields omitted = inherit). */
export interface PriceTierInput {
  aboveInputTokens: number
  inputPerM: string
  outputPerM: string
  cacheReadPerM?: string
  cacheWritePerM?: string
  imageInputPerM?: string
  audioInputPerM?: string
  audioOutputPerM?: string
}

export interface Price {
  id: string
  kind: PriceKind
  model: string
  channelId: string | null
  inputPerM: string
  outputPerM: string
  cacheReadPerM: string
  cacheWritePerM: string
  perRequest: string
  /** phase7 §1.1: price per output image; absent / null on older backends or when unset. */
  perImage?: string | null
  /** phase7 §1.1: per 1M image input tokens; null = billed at `inputPerM`. */
  imageInputPerM?: string | null
  /** phase9 §1.1: per 1M audio input tokens; null = billed at `inputPerM`. */
  audioInputPerM?: string | null
  /** phase9 §1.1: per 1M audio output tokens; null = billed at `outputPerM`. */
  audioOutputPerM?: string | null
  /**
   * phase9 §1.1: per minute of input audio (transcriptions / translations; seconds rounded up).
   * The backend always sends a string: "0" = 未设置 (absent on older backends).
   */
  perMinute?: string | null
  /** phase9 §1.1: per 1M input characters (speech, Unicode code points of `input`); "0" = 未设置. */
  perMCharacters?: string | null
  /** phase8 §3: time-of-day multipliers; absent / null = none. */
  schedule?: PriceSchedulePeriod[] | null
  scheduleTimezone?: string
  /** phase10 §1: context-length tiers (ascending); absent / null = none. */
  tiers?: PriceTier[] | null
  effectiveAt: string
  createdAt: string
  createdBy: string | null
}

export interface PriceInput {
  kind: PriceKind
  model: string
  channelId?: string
  inputPerM: string
  outputPerM: string
  cacheReadPerM: string
  cacheWritePerM: string
  perRequest: string
  /** Omitted when blank (phase7 §1.1, optional). */
  perImage?: string
  /** Omitted when blank = billed at `inputPerM`. */
  imageInputPerM?: string
  /** phase9 §1.1, all omitted when blank (audio in / out fall back to inputPerM / outputPerM). */
  audioInputPerM?: string
  audioOutputPerM?: string
  perMinute?: string
  perMCharacters?: string
  /** Omitted when no periods are set (older backends reject unknown fields). */
  schedule?: PriceSchedulePeriod[]
  scheduleTimezone?: string
  /** phase10 §1: omitted when no tiers are set (older backends reject unknown fields). */
  tiers?: PriceTierInput[]
  effectiveAt?: string
}

export interface ModelEntry {
  model: string
  channels: number
  price: Price | null
}

export type CompatMode = 'strict' | 'lenient'

/**
 * What happens when every covering subscription is out of quota: `block` (HTTP 429)
 * or `wallet` (pay as you go from the wallet). Account-wide billing preference.
 */
export type QuotaOverflow = 'block' | 'wallet'

/** Per-key override of {@link QuotaOverflow}; `''` follows the account setting. */
export type KeyQuotaOverflow = '' | QuotaOverflow

export interface KeyPolicy {
  allowedModels: string[]
  allowedChannels: string[]
  ipAllowlist: string[]
  rpm: number | null
  compatMode: CompatMode
  quotaOverflow: KeyQuotaOverflow
  /** phase8 §2.1; absent on older backends. */
  spendLimit?: SpendLimit | null
}

export interface GatewayKey {
  id: string
  name: string
  prefix: string
  status: EnabledStatus
  policy: KeyPolicy
  expiresAt: string | null
  lastUsedAt: string | null
  createdAt: string
  version: number
}

export interface KeyCreateInput {
  name: string
  policy?: KeyPolicy
  expiresAt?: string
}

export interface KeyPatch {
  name?: string
  status?: EnabledStatus
  policy?: KeyPolicy
  expiresAt?: string
  clearExpiry?: boolean
  version: number
}

export interface KeyCreated {
  key: GatewayKey
  secret: string
}

export type InboundProtocol
  = | 'openai.chat'
    | 'openai.responses'
    | 'anthropic.messages'
    | 'openai.models'
    | 'openai.embeddings'
    | 'rerank'
    | 'openai.images.generations'
    | 'openai.images.edits'
    | 'openai.images.variations'
    | 'openai.audio.transcriptions'
    | 'openai.audio.translations'
    | 'openai.audio.speech'
    | 'openai.completions'
    | 'raw'

export interface FirstByteTiming {
  uploadMs?: number
  parseMs?: number
  acquireMs?: number
  authMs?: number
  routeMs?: number
  admissionMs?: number
  transferMs?: number
  dispatchMs?: number
  convertMs?: number
  connectMs?: number
  gatewayMs: number
  jevMs?: number
  pluginMs?: number
  headersMs?: number
  streamWaitMs?: number
}

export interface FallbackAttempt {
  entryNode?: string
  executionNode?: string
  effortRejected?: boolean
  reasoningReported?: boolean
  requestedEffort?: string
  upstreamEffort?: string
  timing?: FirstByteTiming
  channelId: string
  channelName: string
  statusCode: number
  errorClass: string | null
  durationMs: number
}

export interface RequestLog {
  timing?: FirstByteTiming
  method?: string
  path?: string
  id: string
  requestId: string
  startedAt: string
  user: { id: string, displayName: string } | null
  keyId: string | null
  keyName: string | null
  inbound: InboundProtocol | string
  model: string
  /** Logical model that actually served the request (differs from `model` after a fallback; Round 5). */
  servedModel?: string | null
  channelId: string | null
  channelName: string | null
  upstreamModel: string | null
  stream: boolean
  statusCode: number
  errorClass: string | null
  errorMessage: string | null
  attempts: number
  fallbackPath: FallbackAttempt[] | null
  ttftMs: number | null
  durationMs: number
  usage: {
    input: number
    output: number
    cacheRead: number
    cacheWrite: number
    reasoning: number
    estimated: boolean
    /** phase7 §1.1: image input tokens (image endpoints); absent on older backends. */
    imageInputTokens?: number
    /** phase9 §1.1: audio input / output tokens (audio endpoints); absent on older backends. */
    audioInputTokens?: number
    audioOutputTokens?: number
    /** phase9 §4 #2: Unicode code points of a speech request's `input` (character-billed requests; 0 otherwise). */
    inputCharacters?: number
  }
  /** phase7 §1.1: number of output images (image endpoints); absent / 0 otherwise. */
  imageCount?: number
  /** phase9 §1.1 / §4 #1: billed seconds of input audio, an integer rounded up (8.47 s → 9); absent / 0 otherwise. */
  audioSeconds?: number
  /** phase9 §4 #3: same as `usage.estimated`; for audio requests: no upstream usage, only `perRequest` was charged. */
  usageEstimated?: boolean
  /** null unless the viewer has `stats.all`. */
  cost: string | null
  /** Wallet charge; 0 when a plan subscription covered the request. */
  charge: string
  /** Set when a plan subscription covered the request (Phase 3). */
  subscriptionId: string | null
  /**
   * Tier of the channel that served the request (or of the last attempt when it failed),
   * relative to the requesting user (phase5-api.md §1). `own` / `shared` requests are free:
   * `charge` and `quotaCharge` are 0, `cost` is null. Absent on older backends.
   */
  channelTier?: ChannelTier | null
  /** Sell-price value counted against the plan quota (not charged to the wallet). */
  quotaCharge: string
  /** phase8 §1.1: effective group × time-of-day multiplier (decimal string); absent on older backends. */
  priceMultiplier?: string | null
  /** phase10 §1: `aboveInputTokens` of the sell-price tier applied; null = base prices / not priced / older rows. */
  priceTier?: number | null
  /** phase12 §4: session affinity outcome and rule; null when no rule applied / older backends. */
  affinity?: AffinityOutcome | null
  affinityRule?: string | null
  /** phase13 §3: detected client (rows logged before detection read as unknown); absent on older backends. */
  client?: LogClient | null
  /** Fields protocol conversion dropped or could not convert (comma-separated); null = none / older backends. */
  compatWarnings?: string | null
  /** NOT in the contract: shown in the tooltip when the backend splits the multiplier. */
  groupMultiplier?: string | null
  scheduleMultiplier?: string | null
}

export interface StatsTotals {
  ttftP95Ms?: number | null
  tpsP95?: number | null
  requests: number
  success: number
  /** Only HTTP 5xx responses. */
  errors: number
  /** HTTP 4xx responses, including client disconnects. */
  rejected?: number
  successRate: number
  failureRate?: number | null
  inputTokens: number
  outputTokens: number
  cost: string | null
  charge: string
  latencyP50Ms: number | null
  latencyP95Ms: number | null
  latencyP99Ms: number | null
  ttftP50Ms: number | null
  /** phase12 §5: prompt cache reads / writes; `cacheHitRate` = cacheRead / inputTokens (null without input). Absent on older backends. */
  cacheReadTokens?: number
  cacheWriteTokens?: number
  cacheHitRate?: number | null
}

export interface StatsDaily {
  date: string
  requests: number
  /** Only HTTP 5xx responses. */
  errors: number
  /** HTTP 4xx responses, including client disconnects. */
  rejected?: number
  inputTokens: number
  outputTokens: number
  charge: string
}

export interface StatsByModel {
  model: string
  requests: number
  /** Only HTTP 5xx responses. */
  errors: number
  /** HTTP 4xx responses, including client disconnects. */
  rejected?: number
  inputTokens: number
  outputTokens: number
  charge: string
}

export interface StatsByChannel {
  ttftP95Ms?: number | null
  tpsP95?: number | null
  channelId: string | null
  channelName: string | null
  requests: number
  /** Only HTTP 5xx responses. */
  errors: number
  /** HTTP 4xx responses, including client disconnects. */
  rejected?: number
  latencyP95Ms: number | null
  /** phase12 §5: prompt tokens (input + cache), cache reads and their ratio; absent on older backends. */
  inputTokens?: number
  cacheReadTokens?: number
  cacheHitRate?: number | null
}

/** phase13 §4: per-client breakdown row (prompt tokens = input + cache read + cache write). */
export interface StatsByClient {
  client: string
  name: string
  requests: number
  /** Only HTTP 5xx responses. */
  errors: number
  /** HTTP 4xx responses, including client disconnects. */
  rejected?: number
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  cacheWriteTokens: number
  cacheHitRate: number | null
  /** Affinity hits and bound-session requests (hit + rebound + failover + broken + strict_failed). */
  affinityHits: number
  affinityBound: number
  affinityHitRate: number | null
  charge: string
}

export interface StatsSummary {
  byNode?: { entryNode: string, executionNode: string | null, requests: number, rejected: number, errors: number, ttftP95Ms: number | null, tpsP95: number | null }[]
  from: string
  to: string
  totals: StatsTotals
  daily: StatsDaily[]
  byModel: StatsByModel[]
  byChannel: StatsByChannel[]
  /** phase12 §4: requests per session affinity outcome; absent on older backends. */
  affinity?: Partial<Record<AffinityOutcome, number>>
  /** phase13 §4: per detected client, by requests; absent on older backends. */
  byClient?: StatsByClient[]
}

export interface Wallet {
  userId: string
  balance: string
  reserved: string
  available: string
  currency: string
  version: number
}

export type LedgerKind = 'grant' | 'charge' | 'refund' | 'adjust'

export interface LedgerEntry {
  id: string
  kind: LedgerKind | string
  amount: string
  balanceAfter: string
  refType: 'request' | 'redeem' | 'admin' | 'purchase' | 'referral' | string
  refId: string
  note: string | null
  createdAt: string
}

export type RedeemResult
  = | { kind: 'wallet_credit', amount: string, wallet: Wallet }
    | { kind: 'plan', subscription: Subscription }

export interface BillingSettings {
  enforce: boolean
  version: number
}

export type BatchStatus = 'active' | 'disabled'

export type RedeemBatchKind = 'wallet_credit' | 'plan'

export interface RedeemBatch {
  id: string
  kind: RedeemBatchKind | string
  /** wallet_credit only (null for plan batches). */
  amount: string | null
  /** plan batches only. */
  planId: string | null
  planName: string | null
  periods: number | null
  count: number
  redeemed: number
  maxRedemptionsPerCode: number
  perUserLimit: number
  validFrom: string | null
  expiresAt: string | null
  note: string | null
  status: BatchStatus
  createdAt: string
  createdBy: string
  version: number
}

export interface RedeemBatchInput {
  growth?: boolean
  growthAmount?: string
  /** Omitted → wallet_credit. */
  kind?: RedeemBatchKind
  /** wallet_credit only. */
  amount?: string
  /** plan only. */
  planId?: string
  /** plan only, 1–120. */
  periods?: number
  count: number
  maxRedemptionsPerCode?: number
  perUserLimit?: number
  validFrom?: string
  expiresAt?: string
  note?: string
}

export interface RedeemBatchCreated {
  batch: RedeemBatch
  codes: string[]
}

export interface WalletAdjustInput {
  growth?: boolean
  amount: string
  note: string
  version: number
}

export interface WalletAdjusted {
  wallet: Wallet
  entry: LedgerEntry
}

// ---------------------------------------------------------------------------
// Phase 3: plans & periodic quotas. Mirrors server/internal/subscription JSON.
// ---------------------------------------------------------------------------

/** Built-in meters; phase9 §3 adds `custom:<pluginKey>.<meter>` (billing plugins), typed as plain strings. */
export type QuotaMeter = 'requests' | 'tokens.input' | 'tokens.output' | 'tokens.total' | 'charge' | 'images' | 'audio_seconds'
export type WindowKind = 'calendar' | 'rolling' | 'session' | 'period' | 'flow' | 'lifetime'
export type CalendarUnit = 'day' | 'week' | 'month'

/** Only the fields of `kind` are present (the server omits the others). */
export interface QuotaWindow {
  initial?: string
  perHour?: string
  kind: WindowKind | string
  /** calendar */
  unit?: CalendarUnit | string
  /** calendar: IANA name (stored as "UTC" when omitted). */
  timezone?: string
  /** rolling / session: 5m–31d */
  duration?: string
  /** period: 1h–366d */
  every?: string
}

export interface QuotaRule {
  id: string
  label: string
  meter: QuotaMeter | string
  window: QuotaWindow
  /** Decimal; integer for requests / tokens, money for charge. */
  limit: string
  /** Empty = every model the plan covers. */
  models: string[]
  /** model → decimal multiplier (0–1000); unlisted models count ×1. */
  modelWeights: Record<string, string>
  /**
   * phase9 §3, NOT pinned by the contract: label / unit of a `custom:` meter as
   * snapshotted by the server (read-only; never sent back).
   */
  meterLabel?: string
  meterUnit?: string
  /** phase9 §3: billing plugin version pinned when the plan is saved (read-only; ignored on input). */
  pluginVersionId?: string | null
}

/** phase9 §3: `GET /api/admin/billing/meters` item (built-in and billing-plugin meters). */
export interface MeterOption {
  meter: string
  label: string
  unit?: string
  builtin: boolean
  plugin: { id: string, key: string, name: string, version: string, versionId: string } | null
  /** The rule limit must be an integer. */
  integer: boolean
}

export type PlanStatus = 'active' | 'archived'

export type PlanScope = 'regular' | 'activity' | 'all'

export interface PlanSummary {
  groups: { group: string, hidden: boolean, count: number }[]
  membership: { enabled: boolean, levels: { name: string }[] | null }
}

export type PurchaseRequirementKind = 'active' | 'paidActive' | 'purchaseCount'

/** An empty object clears the condition. Omitting it in a patch keeps the previous value. */
export interface PurchaseRequirement {
  kind?: PurchaseRequirementKind
  planIds?: string[]
  count?: number
  memberLevels?: number[]
  levelLimits?: { level: number, ruleId: string, limit: string }[]
}

export interface Plan {
  purchaseRequirement?: PurchaseRequirement
  allowWeeklyFlex?: boolean
  /** 100 basis points = 1% of the base weekly limit. */
  weeklyFlexBps?: number
  weeklyFlexCooldownDays?: number
  weeklyFlexTriggerBps?: number
  allowFinishDepleted?: boolean
  stock?: number
  hidden?: boolean
  id: string
  name: string
  description: string
  listPrice: string | null
  /** Length of one period, e.g. "30d" (1h–366d). */
  duration: string
  /** Empty = all models. */
  models: string[]
  rules: QuotaRule[]
  stackable: boolean
  /** Plans of one group can be upgraded into each other; "" = ungrouped. */
  group?: string
  status: PlanStatus
  /** Live (active, unexpired) subscriptions. */
  subscribers: number
  version: number
  createdAt: string
  updatedAt: string
}

/** User-facing catalog entry (`GET /api/plans`): no admin-only data (subscribers, status, version). */
export interface CatalogPlan {
  stock?: number
  hidden?: boolean
  id: string
  name: string
  description: string
  listPrice: string | null
  duration: string
  models: string[]
  rules: QuotaRule[]
  stackable: boolean
  group?: string
}

export interface PlanInput {
  purchaseRequirement?: PurchaseRequirement
  allowWeeklyFlex?: boolean
  weeklyFlexBps?: number
  weeklyFlexCooldownDays?: number
  weeklyFlexTriggerBps?: number
  allowFinishDepleted?: boolean
  stock?: number
  hidden?: boolean
  name: string
  description: string
  listPrice: string | null
  duration: string
  models: string[]
  rules: QuotaRule[]
  stackable: boolean
  group?: string
  status?: PlanStatus
}

export type PlanPatch = Partial<PlanInput> & {
  version: number
  /** Also write the model list to the plan's active subscriptions (they keep their grant-time snapshot otherwise). */
  syncSubscriptionModels?: boolean
  /** Copy compatible limits into existing active subscriptions; preserve usage and windows. */
  syncSubscriptionLimits?: boolean
  syncSubscriptionRules?: boolean
  syncSubscriptionWeights?: boolean
}

/** Advisory only. No rate or balance prediction when recent activity is sparse. */
export interface UsageForecast {
  asOf: string
  through: string
  remainingTokens?: number
  days: number
  rate?: string
  budget?: string
  left?: string
  exhaustsAt?: string
}

export interface WeeklyFlexTerms {
  bps: number
  cooldownDays: number
  triggerBps: number
}

export interface WeeklyFlexInput extends WeeklyFlexTerms {
  ruleId: string
  windowStart: string
  resetsAt: string
  limit: string
}

export interface WeeklyFlex extends WeeklyFlexTerms {
  status: 'standby' | 'available' | 'paused' | 'cooldown' | 'active' | 'deducted'
  baseLimit: string
  cap: string
  spent: string
  /** Minimum after a full draw for offers, actual next limit once active. */
  nextLimit: string
  availableAt?: string
}

export interface RuleUsage extends QuotaRule {
  weeklyFlex?: WeeklyFlex
  forecast?: UsageForecast
  /** Weighted usage in the current window. */
  used: string
  /** null: session window not started yet. */
  windowStart: string | null
  /** null: lifetime, or rolling / session with nothing to reset. */
  resetsAt: string | null
  remaining: string
  exceeded: boolean
}

export type SubscriptionStatus = 'active' | 'expired' | 'cancelled'
export type SubscriptionSource = 'admin' | 'redeem' | 'purchase'

export interface Subscription {
  canFinishDepleted?: boolean
  benefitGroupId?: string
  id: string
  user: { id: string, displayName: string }
  /** Name from the grant-time snapshot. */
  plan: { id: string, name: string }
  status: SubscriptionStatus | string
  startsAt: string
  endsAt: string
  source: SubscriptionSource | string
  models: string[]
  rules: RuleUsage[]
  createdAt: string
  /** The user's chosen position among their active subscriptions (0 = used first); null = after them. */
  useOrder?: number | null
}

// ---------------------------------------------------------------------------
// Round 15 (phase15-api.md): wallet purchases of plans and referral rebates.
// ---------------------------------------------------------------------------

export type PurchaseAction = 'new' | 'renew' | 'upgrade'

/** phase15 §3.1: an active subscription that can be upgraded to the option's plan. */
export interface UpgradeOption {
  memberDiscount?: boolean
  fromSubscriptionId: string
  fromPlanId: string
  /** Name from the subscription snapshot. */
  fromPlanName: string
  /** Current listPrice of the old plan (null: not for sale, counted as 0). */
  fromPrice: string | null
  /** Price to pay right now: the new plan's price minus `credit`. */
  price: string
  /** Value of the unused time of the current plan, deducted from the price. */
  credit: string
  remainingSeconds: number
  /** End date after the upgrade: a new term of the plan starting now. */
  endsAt: string
}

/** phase15 §3.1: one plan on the purchase page (prices computed by the server). */
export interface PurchaseOption {
  memberDiscount?: boolean
  plan: CatalogPlan
  purchaseRequirement?: {
    kind?: PurchaseRequirementKind
    planMet?: boolean
    memberLevels?: number[]
    currentLevel?: number
    quotaMode?: 'base' | 'level'
    planNames: string[]
    met: boolean
    count?: number
    progress?: number
  }
  /** Positive price, in stock and eligible at the time of the quote. */
  purchasable: boolean
  /** Action of a direct purchase. */
  action: 'new' | 'renew'
  /** Direct purchase price after discounts ( null when not purchasable). */
  price: string | null
  renewSubscriptionId: string | null
  /** action = renew: the current end date. */
  currentEndsAt: string | null
  /** End date after a direct purchase. */
  newEndsAt: string | null
  /** Ascending by price. */
  upgrades: UpgradeOption[]
}

/** Single-plan replay. Days are trailing 24h intervals, oldest first. */
export interface PlanReplay {
  planId: string
  requests: number
  groupRequests: number
  walletOnlyTotal?: string
  days: (0 | 1 | 2)[]
  shortByRule?: Record<string, number>
  recent: { requests: number, input: number, output: number, cacheRead: number }
  tokenEstimates?: Record<string, number>
}

export interface PurchaseInsights {
  plans: PlanReplay[]
  tooMany?: boolean
}

/** `GET /api/billing/purchase/options`. */
export interface PurchaseOptions {
  /** Wallet available balance (balance − reserved). */
  available: string
  currency: string
  plans: PurchaseOption[]
  /** The user's live subscriptions (optional for older servers). */
  subscriptions?: ActiveSubscription[]
}

/** A live subscription as listed in the purchase options. */
export interface ActiveSubscription {
  id: string
  planId: string
  planName: string
  /** Snapshot of covered models ([] = all models). */
  models: string[]
  endsAt: string
}

/** `POST /api/billing/purchase` body. */
export interface PurchaseInput {
  planId: string
  /** Present: upgrade from this subscription. */
  fromSubscriptionId?: string
  /** The price shown to the user; a higher actual price is rejected (409 price_changed). */
  expectedPrice: string
  /** Acknowledged snapshot of all limits for offers with level-specific quota. */
  expectedLimits?: Record<string, string>
}

/** `POST /api/billing/purchase` response. */
export interface PurchaseResult {
  /** Purchase record id. */
  id: string
  action: PurchaseAction
  /** Amount actually charged. */
  price: string
  wallet: Wallet
  subscription: Subscription
}

/** `GET /api/billing/purchases` item. */
export interface PurchaseRecord {
  id: string
  action: PurchaseAction | string
  planId: string
  planName: string
  fromPlanName: string | null
  price: string
  subscriptionId: string
  createdAt: string
}

/** phase15 §4.4: someone who signed up through my invite link (name masked). */
export interface Invitee {
  displayName: string
  joinedAt: string
  /** Rebates this invitee has earned me in total. */
  rebateTotal: string
}

/** `GET /api/billing/referral`. */
export interface ReferralInfo {
  enabled: boolean
  /** Current rebate percentage. */
  rate: string
  minRecharge: string
  code: string
  /** `{publicUrl}/login?invite=<code>`. */
  link: string
  invitedCount: number
  paidInvitees: number
  rebateTotal: string
  /** Newest 50 invitees. */
  invitees: Invitee[]
}

/** `GET /api/billing/referral/rebates` item. */
export interface ReferralRebate {
  id: string
  inviteeName: string
  /** The invitee's recharge amount. */
  recharge: string
  /** Rate at the time (percentage). */
  rate: string
  rebate: string
  createdAt: string
}

/** Site-wide payout record with both account identities (billing.manage). */
export interface AdminReferralRebate extends ReferralRebate {
  inviterId: string
  inviterName: string
  inviteeId: string
}

export interface BindReferralInput {
  inviterId: string
  inviteeId: string
  backfill: boolean
  note?: string
}

export interface ReferralBinding {
  inviterId: string
  inviterName: string
  inviteeId: string
  inviteeName: string
  alreadyBound: boolean
  backfill: boolean
  enabled: boolean
  rate: string
  minRecharge: string
  alreadyPaid: number
  ineligible: number
  items: { redemptionId: string, rechargedAt: string, recharge: string, rebate: string }[]
  total: string
  previewKey: string
}

/** `GET / PUT /api/billing/preferences` (billing.own). */
export interface BillingPreferences {
  quotaOverflow: QuotaOverflow
}

export interface GrantInput {
  userId: string
  planId: string
  periods: number
}

/**
 * Bulk subscription target (phase7-api.md §3): explicit subscription ids, or every active
 * subscription of a plan (`planId: null` = every plan).
 */
/** Explicit subscriptions, or every active one matching the filters (any of planIds AND a member of any of groupIds; [] = no restriction). */
export type SubscriptionTarget = { ids: string[] } | { filter: AudienceFilter } | { status: 'active', planIds: string[], groupIds: string[] }

/** `POST /api/admin/billing/subscriptions/reset-quota` body. */
export interface ResetQuotaInput {
  target: SubscriptionTarget
  /** Rule ids; null = every rule. */
  rules: string[] | null
  includeLifetime: boolean
  /** ≤200. */
  note: string
}

export interface AdjustQuotaInput {
  target: SubscriptionTarget
  ruleId: string
  limit?: string
  remaining?: string
  note: string
}

export type AdjustResetTimeInput = {
  target: SubscriptionTarget
  kind: ResetCardKind
  note: string
  previewKey?: string
} & (
  | { resetAt: string, includeUnstarted: boolean, offsetMinutes?: never }
  | { offsetMinutes: number, resetAt?: never, includeUnstarted?: never }
)

export interface AdjustResetTimeResult extends BulkSubscriptionResult {
  previewKey: string
  changedRules: number
  noMatchingRule: number
  unstarted: number
  outOfRange: number
  unchanged: number
  changes: {
    subscriptionId: string
    userName: string
    planName: string
    ruleId: string
    label: string
    used: string
    before: string | null
    after: string
  }[]
}

export interface SendNotificationInput {
  target: { userIds: string[], groupIds: string[] } | { filter: AudienceFilter }
  title: string
  body: string
  link: string
  severity: NotificationSeverity
  idempotencyKey: string
  forceEmail?: boolean
}

export interface SendNotificationResult {
  eventId?: string
  recipients: number
  alreadySent: boolean
  emailQueued: number
  emailSkipped: number
}

export type EmailDeliveryStatus = 'pending' | 'sending' | 'sent' | 'failed' | 'skipped' | 'held' | 'merged'
export interface EmailDelivery {
  id: string
  userId: string
  userName: string
  eventId: string | null
  title: string
  type: string
  kind: 'event' | 'digest' | 'summary'
  forceEmail: boolean
  status: EmailDeliveryStatus
  attempts: number
  nextAttemptAt: string | null
  sentAt: string | null
  lastError: string | null
  createdAt: string
  updatedAt: string
}

/** `POST /api/admin/billing/subscriptions/extend` body. */
export interface ExtendSubscriptionsInput {
  target: SubscriptionTarget
  /** 1h–366d, e.g. "7d". */
  duration: string
  note: string
}

export interface BulkSubscriptionResult {
  affected: number
  /** At most the first 500 ids. */
  subscriptions: string[]
}

// ---------------------------------------------------------------------------
// Round 11: quota reset cards (phase11-api.md §2)
// ---------------------------------------------------------------------------

/** `5h`: 5-hour windows; `weekly`: 7-day windows; `both`: both at once. */
export type ResetCardKind = '5h' | 'weekly' | 'both'
/** `expired` is derived (available and `expiresAt` passed). */
export type ResetCardStatus = 'available' | 'used' | 'expired' | 'revoked'

/** Recipients of a batch; name snapshots are filled by the server. */
export type ResetCardTarget =
  | { type: 'users', userIds: string[] }
  | { type: 'group', groupId: string, groupName?: string }
  | { type: 'plan', planId: string, planName?: string }
  | { type: 'all' }
  /** Any of the groups AND an active subscription of any of the plans ([] = no restriction). */
  | { type: 'filter', filter?: AudienceFilter, groupIds?: string[], planIds?: string[], groupNames?: string[], planNames?: string[] }

export interface ResetCardCounts {
  issued: number
  used: number
  available: number
  expired: number
  revoked: number
}

export interface ResetCardBatch {
  id: string
  kind: ResetCardKind
  /** Cards per recipient. */
  quantity: number
  recipients: number
  target: ResetCardTarget
  /** Plan restriction; [] = every plan. */
  plans: { id: string, name: string }[]
  expiresAt: string | null
  note: string
  status: 'active' | 'revoked'
  counts: ResetCardCounts
  createdBy: { id: string, displayName: string }
  createdAt: string
  revokedAt: string | null
}

export interface ResetCard {
  id: string
  batchId: string
  user: { id: string, displayName: string }
  kind: ResetCardKind
  status: ResetCardStatus | string
  expiresAt: string | null
  /** Plan restriction; [] = every plan. */
  plans: { id: string, name: string }[]
  note: string
  createdAt: string
  usedAt: string | null
  /** The subscription the card was used on. */
  subscription: { id: string, planName: string } | null
  revokedAt: string | null
}

/** `GET /api/billing/reset-cards`. */
export interface MyResetCards {
  /** Usable cards first (soonest to expire first), then the rest; at most 500. */
  items: ResetCard[]
  /** Usable cards by kind. */
  available: Record<ResetCardKind, number>
}

/** `POST /api/admin/billing/reset-cards/batches` body. */
export interface ResetCardIssueInput {
  kind: ResetCardKind
  /** 1–100 per recipient. */
  quantity: number
  expiresAt: string | null
  /** Plan restriction; [] = every plan. */
  planIds: string[]
  /** ≤200. */
  note: string
  target: ResetCardTarget
}

/** Issue result (dry run: `batch` null). */
export interface ResetCardIssueResult {
  recipients: number
  cards: number
  batch: ResetCardBatch | null
}

/** A subscription a card can be used on, with the rules it would reset. */
export interface ResetCardTargetSubscription {
  id: string
  plan: { id: string, name: string }
  endsAt: string
  rules: RuleUsage[]
  /** Some affected window has usage. */
  hasUsage: boolean
}

/** `GET /api/billing/reset-cards/{id}/preview`. */
export interface ResetCardPreview {
  card: ResetCard
  /** Server time of the preview. */
  now: string
  /** Applicable live subscriptions only (empty for unusable cards). */
  subscriptions: ResetCardTargetSubscription[]
}

/** `POST /api/billing/reset-cards/{id}/use`. */
export interface ResetCardUseResult {
  card: ResetCard
  subscription: Subscription
  /** Ids of the rules that were reset. */
  rules: string[]
}

// ---------------------------------------------------------------------------
// Phase 2: plugins. Mirrors server/internal/plugin JSON tags.
// ---------------------------------------------------------------------------

export type PluginSource = 'builtin' | 'bundled' | 'upload' | 'editor'
export type PluginApproval = 'pending' | 'approved' | 'rejected'
export type PluginExtends = 'openai.chat' | 'anthropic.messages'
export type PluginTemplate = 'openai-compatible' | 'anthropic-compatible' | 'custom-protocol' | 'custom-route' | 'blank'
/** phase9 §2: `custom` = the plugin implements the whole upstream protocol (buildRequest / parseResponse / parseStream). */
export type PluginProtocol = 'custom'
/** phase9 §3: manifest `kind` (a plugin may be both). Absent on older backends = channel. */
export type PluginKind = 'channel' | 'billing'

/** phase9 §3: a meter declared by a billing plugin (`computeUnits` lives in code). */
export interface BillingMeterDecl {
  label: string
  unit?: string
}

/** phase9 §3: a meter as listed on `Plugin.meters`. */
export interface BillingMeterInfo extends BillingMeterDecl {
  name: string
}
export type CapabilityOutput = 'balance' | 'quota' | 'models' | 'usage' | 'health' | 'json'

export interface PluginVersionSummary {
  id: string
  version: string
  approval: PluginApproval
  publishedAt: string
  publishedBy: string | null
  contentHash: string
  riskCount: number
}

export interface Plugin {
  id: string
  key: string
  name: string
  description: string
  author: string
  homepage: string
  source: PluginSource
  status: EnabledStatus
  version: number
  createdAt: string
  updatedAt: string
  /** Newest approved version. */
  latest: PluginVersionSummary | null
  /** Newest version awaiting approval. */
  pending: PluginVersionSummary | null
  /** Channels pinned to any version of this plugin. */
  channels: number
  hasDraft: boolean
  /** `extends` of the latest approved version ("" when none, and for custom-protocol / billing-only plugins). */
  extends: PluginExtends | ''
  /** phase9 §2: `protocol` of the latest approved version; "" = inherits `extends`. Absent on older backends. */
  protocol?: PluginProtocol | '' | string
  /** phase9 §3: `kind` of the latest approved version (server defaults to ["channel"]). Absent on older backends. */
  kind?: (PluginKind | string)[] | PluginKind | string | null
  /** phase9 §3: billing meters of the latest approved version (`[]` unless kind has billing). */
  meters?: BillingMeterInfo[] | Record<string, BillingMeterDecl> | null
  /** Only on `GET /api/plugins/{id}`, newest first. */
  versions?: PluginVersionSummary[]
}

export interface ModelDefault {
  model: string
  upstreamModel: string
}

export interface StorageQuota {
  maxKeys: number
  maxBytes: number
  /** `memory`: kept in memory and written back about once a second. */
  mode?: 'memory' | string
}

export interface PluginPermissions {
  network: string[] | null
  secrets: string[] | null
  storage?: StorageQuota | null
  schedule: string[] | null
  dangerous: string[] | null
}

export interface CapabilityDecl {
  output: CapabilityOutput | string
  userTriggerable: boolean
  schedule?: { minInterval: string } | null
  cacheTtl?: string
  timeout?: string
  label?: string
}

export type SchemaPropertyType = 'string' | 'number' | 'integer' | 'boolean'

export interface SchemaProperty {
  type: SchemaPropertyType
  title?: string
  description?: string
  default?: unknown
  enum?: unknown[]
  minimum?: number
  maximum?: number
  minLength?: number
  maxLength?: number
  pattern?: string
  'x-secret'?: boolean
  'x-group'?: string
  'x-help'?: string
}

export interface ConfigSchema {
  type: 'object'
  properties: Record<string, SchemaProperty> | null
  required?: string[] | null
}

export type UiFormat = '' | 'text' | 'number' | 'money' | 'percent' | 'boolean' | 'datetime' | 'relativeTime'
export type UiSlot = 'channel.detail.capabilities' | 'channel.detail.overview' | 'channel.list.badge'
export type UiNodeType = 'statGroup' | 'stat' | 'keyValue' | 'table' | 'progress' | 'badge' | 'alert' | 'markdown' | 'link'

export interface UiColumn {
  key: string
  label: string
  format?: UiFormat
}

export interface UiNode {
  type: UiNodeType | string
  label?: string
  text?: string
  level?: 'info' | 'warning' | 'error' | 'success' | string
  href?: string
  bind?: string
  currencyBind?: string
  valueBind?: string
  maxBind?: string
  rowsBind?: string
  format?: UiFormat | string
  columns?: UiColumn[]
  items?: UiNode[]
}

export interface UiAction {
  label: string
  capability: string
  confirm?: string
}

export interface UiContribution {
  slot: UiSlot | string
  title?: string
  component: UiNode
  actions?: UiAction[]
}

/** One entry of a manifest's routes (docs/contracts/plugin-routes.md). */
export interface PluginRoute {
  base: string
  method?: string
  path?: string
  upstreamPath?: string
  model?: string
  stream?: string
  text?: string[] | null
  usage?: 'perRequest' | Record<string, string | string[]>
  task?: { kind: string, create?: string, lookup?: string }
  query?: string[] | null
  forwardHeaders?: string[] | null
  auth?: string
  retry?: string
  /** JavaScript stages (docs/contracts/plugin-route-handlers.md). */
  handler?: { name: string, on: string[] } | null
}

/** GET /api/admin/gateway/routes. */
export interface GatewayRouteProvider {
  channelId: string
  channelName: string
  pluginId: string
  pluginName: string
  pluginVersion: string
  upstreamPath: string
  active: boolean
  reason?: 'disabled' | 'not_platform' | 'conflict' | string
  /** Billed per request without a per-request price: these models are free. */
  unpricedModels?: string[]
}
export interface GatewayRoute {
  method: string
  path: string
  source: 'core' | 'plugin'
  providers: GatewayRouteProvider[]
}
export interface GatewayRoutesResponse {
  pluginRoutesEnabled: boolean
  items: GatewayRoute[]
}

/** POST /api/admin/gateway/routes/dry-run. */
export interface RouteDryRunRequest {
  method: string
  path: string
  headers?: Record<string, string>
  body?: unknown
}
export interface RouteDryRunCandidate {
  channelId: string
  channelName: string
  plugin: string
  pluginVersion: string
  breaker: string
  method: string
  url: string
  headers: Record<string, string>
  body: unknown
  logs: { level: string, message: string }[]
  error: string | null
}
export interface RouteDryRunResult {
  enabled: boolean
  method: string
  path: string
  model: string
  stream: boolean
  controlText: string | null
  candidates: RouteDryRunCandidate[]
}

export interface PluginManifest {
  id: string
  name: string
  version: string
  sdk: number
  description?: string
  author?: string
  homepage?: string
  /** Empty / absent for custom-protocol and billing-only plugins. */
  extends: PluginExtends | string
  /** phase9 §2 (`inherits` in the contract prose is the same thing as `extends`). */
  inherits?: string
  /** phase9 §2: "custom" = full upstream protocol implemented by the plugin. */
  protocol?: PluginProtocol | string
  /** phase9 §3: plugin kinds; absent = channel. */
  kind?: (PluginKind | string)[] | PluginKind | string | null
  /** phase9 §3: billing meters declared by a billing plugin. */
  billing?: { meters?: Record<string, BillingMeterDecl> | null } | null
  entry?: string
  defaults: { baseUrl?: string, models?: ModelDefault[] | null }
  configSchema?: ConfigSchema | null
  permissions: PluginPermissions
  capabilities: Record<string, CapabilityDecl> | null
  hooks: string[] | null
  uiContributions: UiContribution[] | null
  routes?: PluginRoute[] | null
}

export interface RiskFinding {
  rule: string
  file: string
  line: number
  message: string
}

export interface PermissionDiff {
  added: string[] | null
  removed: string[] | null
}

export interface PluginVersion extends PluginVersionSummary {
  pluginId: string
  manifest: PluginManifest | null
  files: Record<string, string> | null
  risk: RiskFinding[] | null
  approvedBy: string | null
  approvedAt: string | null
  approvalNote: string | null
  permissionDiff: PermissionDiff
}

export interface PluginDraft {
  files: Record<string, string>
  baseVersionId: string | null
  updatedAt: string
  /** 0 when no draft row exists yet (the first PUT creates it). */
  version: number
}

export interface BuildDiagnostic {
  file: string
  line: number
  column: number
  severity: 'error' | 'warning' | string
  message: string
}

export interface BuildResult {
  ok: boolean
  manifest: PluginManifest | null
  diagnostics: BuildDiagnostic[] | null
  risk: RiskFinding[] | null
  bundleBytes: number
}

export interface ImportResult {
  plugin: Plugin
  draft: PluginDraft | null
  build: BuildResult
}

export interface MockFetch {
  match: { method?: string, url: string }
  response: { status: number, headers?: Record<string, string>, json?: unknown, body?: string }
}

/**
 * phase9 §2: canonical stream events produced by parseStream / endStream
 * (a subset of Chat Completions stream chunks).
 */
export type CanonicalEvent
  = | { type: 'delta', content?: string, reasoning?: string, toolCalls?: unknown[] }
    | { type: 'finish', reason: string }
    | { type: 'usage', usage: Record<string, unknown> }
    | { type: 'error', message: string, status?: number }

/** A §6 mock test case (or `{case: "tests/x.json"}`); the server rejects unknown fields. */
export interface PluginTestCase {
  name?: string
  case?: string
  capability?: string
  hook?: string
  input?: unknown
  request?: unknown
  /** phase9 §2 `hook: "parseStream"`: upstream byte chunks (UTF-8 text) fed to parseStream one call each, then endStream. */
  chunks?: string[]
  /** Same as `chunks` for binary data (appended after `chunks`). */
  chunksBase64?: string[]
  /** phase9 §2 parseResponse / normalizeError: mocked upstream response; `body` is a string or any JSON value. */
  response?: { status: number, headers?: Record<string, string>, body?: unknown }
  /** phase9 §3 billing meter test: `usage` + `billingCtx` → units. */
  meter?: string
  usage?: Record<string, unknown>
  billingCtx?: Record<string, unknown>
  config?: Record<string, unknown>
  secrets?: Record<string, string>
  baseUrl?: string
  fetch?: MockFetch[]
  /** Subset match; streaming cases compare `output` with the event array. */
  expect?: { output?: unknown, error?: string }
}

/** phase9 §2: one parseStream / endStream invocation of a streaming test. NOT pinned by the contract. */
export interface PluginStreamCall {
  hook: 'parseStream' | 'endStream' | string
  /** Index of the input chunk (absent for endStream). */
  chunk?: number
  durationMs: number
  events?: CanonicalEvent[] | null
  error?: string | null
}

export interface PluginLogLine {
  level: string
  message: string
}

export interface FetchRecord {
  method: string
  url: string
  status: number
  error?: string
  durationMs: number
}

export interface PluginTestResult {
  ok: boolean
  output: unknown
  error: string | null
  logs: PluginLogLine[] | null
  fetches: FetchRecord[] | null
  durationMs: number
  /** Why the expectation failed, if it did. */
  expectation: string | null
  /**
   * phase9 §2 streaming tests: the backend returns the event array as `output`
   * and the session's total JS time as `durationMs`. The fields below are NOT
   * sent by the backend today; they are rendered when present.
   */
  events?: CanonicalEvent[] | null
  /** Events converted to Chat Completions chunks (else converted in the browser). */
  chatChunks?: unknown[] | null
  /** Per-call timing. */
  calls?: PluginStreamCall[] | null
  /** Present when the draft did not build. */
  build?: BuildResult
}

export interface CapabilityResult {
  ok: boolean
  unsupported: boolean
  output: unknown
  error: string | null
  durationMs: number
  fetchedAt: string
  pluginVersion: string
}

export interface CapabilityInfo {
  name: string
  label: string
  output: CapabilityOutput | string
  userTriggerable: boolean
  /** Minimum schedule interval ("" when not scheduled). */
  schedule: string
}

export interface ChannelCapabilities {
  plugin: ChannelPluginRef | null
  capabilities: CapabilityInfo[]
  results: Record<string, CapabilityResult>
  ui: UiContribution[]
}

// ---------------------------------------------------------------------------
// Round 5: route rules & system settings (docs/contracts/phase4-api.md §2, §3).
// ---------------------------------------------------------------------------

export type RouteStrategy = 'priority' | 'weighted' | 'round_robin' | 'least_latency' | 'lowest_cost' | 'adaptive'
export type ProtocolPreference = 'native_first' | 'ignore'
/** Status-code based retry classes; see lib/retry.ts for labels and defaults. */
export type RetryOn = 'rate_limit' | 'server_error' | 'timeout' | 'network' | 'auth_error' | 'not_found' | 'client_error'

export interface RouteTarget {
  channelId: string
  /** null = keep the channel's own priority. */
  priority: number | null
  /** null = keep the channel's own weight. */
  weight: number | null
}

export interface RouteMatch {
  daily?: { start: string, end: string, timezone: string }
  /** Exact logical model names or `*` globs ("gpt-*", "*"); 1–100. */
  models: string[]
  /** Empty = every role. */
  roles: Role[]
}

export interface RouteRetry {
  /** 1–5, including the first attempt. */
  maxAttempts: number
  retryOn: RetryOn[]
}

export interface RouteRule {
  preferTargets?: boolean
  id: string
  name: string
  description: string
  enabled: boolean
  position: number
  match: RouteMatch
  targets: RouteTarget[]
  strategy: RouteStrategy
  protocolPreference: ProtocolPreference
  retry: RouteRetry
  fallbackModels: string[]
  version: number
  createdAt: string
  updatedAt: string
}

/** Writable fields of a rule (create body; PATCH adds `version`). */
export interface RouteRuleInput {
  preferTargets?: boolean
  name: string
  description: string
  enabled: boolean
  match: RouteMatch
  targets: RouteTarget[]
  strategy: RouteStrategy
  protocolPreference: ProtocolPreference
  retry: RouteRetry
  fallbackModels: string[]
}

export type RouteRulePatch = Partial<RouteRuleInput> & { version: number }

export type PreviewInbound = 'openai.chat' | 'openai.responses' | 'anthropic.messages' | 'openai.embeddings' | 'rerank' | 'openai.images.generations' | 'openai.audio.transcriptions' | 'openai.audio.speech' | 'openai.completions'
export type BreakerState = 'closed' | 'open' | 'half_open'

export interface RoutePreviewInput {
  model: string
  /** Omitted = the current user. */
  userId?: string
  inbound: PreviewInbound
}

export interface RouteCandidate {
  model?: string
  effectiveWeight?: number
  channelId: string
  channelName: string
  channelType: ChannelType | string
  priority: number
  weight: number
  upstreamDialect: string
  conversionHops: number
  breaker: BreakerState | string
  latencyMs: number | null
  costPerM: string | null
  /** Why the channel is skipped (breaker open, protocol unsupported …); null when it is tried. */
  skipped: string | null
  /** Channel tier relative to the previewed user (absent on older backends). */
  tier?: ChannelTier | string
}

export interface RoutePreview {
  rule: { id: string, name: string } | null
  strategy: RouteStrategy | string
  maxAttempts: number
  candidates: RouteCandidate[]
  fallbackModels: string[]
  /** Tier order the gateway tries (own → shared → platform); absent on older backends. */
  tierOrder?: (ChannelTier | string)[]
}

export interface SystemSettings {
  site: {
    name: string
    announcement: string
    landingEnabled: boolean
    docsUrl: string
    /** phase5-api.md §3.1: anonymous visitors may open `/models` (default true; absent on older backends). */
    publicModelPlaza: boolean
  }
  auth: {
    registrationMode: RegistrationMode
    allowedEmailDomains: string[]
  }
  billing: {
    enforce: boolean
    reservationCap?: string
    signupCredit: string
    /** phase15 §4.1: referral rebates (absent on older backends → off / "10" / "0"). */
    referralEnabled?: boolean
    /** Rebate percentage, decimal string 0–100 (at most 2 decimals). */
    referralRate?: string
    /** Minimum single wallet recharge (redeem code) that earns a rebate. */
    referralMinRecharge?: string
  }
  gateway: {
    maxAttempts: number
    logRetentionDays: number
    /** Serve the pass-through routes of plugins (absent on older backends → off). */
    pluginRoutesEnabled?: boolean
    disconnectDrainSeconds?: number
    /** Retry classes for requests no route rule matches (absent on older backends → default). */
    retryOn: RetryOn[]
    /** Session affinity (phase12-api.md §1); absent on older backends. */
    affinity?: AffinityConfig
  }
  /** Round 6 (phase6-api.md §1); absent on older backends. */
  notifications?: NotificationSettings
}

export type SmtpSecurity = 'starttls' | 'tls' | 'none'

/** `settings.notifications` (phase6-api.md §1). The SMTP password is write-only. */
export interface NotificationSettings {
  smtp: {
    host: string
    port: number
    security: SmtpSecurity
    username: string
    /** Read side only: whether a password is stored (database or env). */
    passwordSet: boolean
    from: string
  }
  enabled: boolean
  emailRateLimitPerHour: number
}

// ---------------------------------------------------------------------------
// Round 12: session affinity (phase12-api.md). Field names follow new-api.
// ---------------------------------------------------------------------------

export type AffinityMode = 'off' | 'prefer' | 'strict'
/** '' = new-api's legacy form (skip_retry_on_failure decides: true = strict, else the global mode). */
export type AffinityRuleMode = '' | 'inherit' | AffinityMode

export interface AffinityKeySource {
  /** 'gjson' (path into the JSON body) | 'request_header' (key) | 'anchor' (OmniGate: conversation fingerprint, no key/path); other values are rejected. */
  type: 'gjson' | 'request_header' | 'anchor' | string
  key?: string
  path?: string
}

export interface AffinityOperation {
  mode: 'pass_headers'
  value: string[]
  keep_origin: boolean
}

export interface AffinityRule {
  name: string
  model_regex: string[]
  path_regex: string[]
  user_agent_include: string[]
  key_sources: AffinityKeySource[]
  value_regex: string
  /** 0 = default_ttl_seconds. */
  ttl_seconds: number
  param_override_template: { operations: AffinityOperation[] } | null
  skip_retry_on_failure: boolean
  session_mode: AffinityRuleMode
  include_using_group: boolean
  include_model_name: boolean
  include_rule_name: boolean
  /** OmniGate extension: add a per-conversation prompt_cache_key to OpenAI-format upstream bodies without one. */
  inject_prompt_cache_key: boolean
  /** OmniGate extension: header (e.g. Session_id) set to a per-conversation UUID on OpenAI-format upstream requests without it; '' = off. */
  inject_session_header: string
  /** OmniGate extension (phase13 §5): detected client ids the rule applies to; [] = any client. Absent in new-api documents. */
  client_include: string[]
}

export interface AffinityConfig {
  enabled: boolean
  session_mode: AffinityMode
  switch_on_success: boolean
  keep_on_channel_disabled: boolean
  max_entries: number
  default_ttl_seconds: number
  rules: AffinityRule[]
}

/** GET /api/admin/affinity/stats. */
export interface AffinityStats {
  entries: number
  maxEntries: number
  /** Live bindings per rule name. */
  rules: Record<string, number>
}

// Round 13: client detection (phase13-api.md).

export type ClientKind = 'agent' | 'chat' | 'sdk' | 'tool' | 'unknown'

/** GET /api/clients item: a client the backend recognises (clientdetect.Known). */
export interface ClientInfo {
  id: string
  name: string
  kind: ClientKind
}

/** request_logs.client / client_version (phase13-api.md §3). */
export interface LogClient {
  id: string
  name: string
  version: string | null
}

/** request_logs.affinity (phase12-api.md §4). */
export type AffinityOutcome = 'hit' | 'new' | 'miss' | 'rebound' | 'failover' | 'broken' | 'strict_failed' | 'off'

export type SettingsSection = keyof SystemSettings
export type SettingSource = 'db' | 'env' | 'default'

/** Env-only configuration shown read-only on the settings page. */
export interface ReadonlySettings {
  currency?: unknown
  publicUrl?: unknown
  channelsAllowPrivateNetwork?: unknown
  loginProviders?: unknown
  env?: unknown
  [key: string]: unknown
}

export interface SettingsResponse {
  settings: SystemSettings
  /** Per field (`"site.name"`) where the value comes from. */
  sources: Record<string, SettingSource | string>
  readonly: ReadonlySettings
  version: number
}

/** Partial update: per section, each field a value or `null` (= back to env / default). */
export type SettingsPatchBody = {
  [S in Exclude<SettingsSection, 'notifications'>]?: { [F in keyof SystemSettings[S]]?: SystemSettings[S][F] | null }
} & {
  /** Nested like the read side; `smtp.password` is write-only (no `passwordSet`). */
  notifications?: {
    smtp?: { [F in keyof Omit<NotificationSettings['smtp'], 'passwordSet'>]?: NotificationSettings['smtp'][F] | null } & { password?: string | null }
    enabled?: boolean | null
    emailRateLimitPerHour?: number | null
  }
}

export interface SettingsPatch {
  version: number
  settings: SettingsPatchBody
}

// ---------------------------------------------------------------------------
// Phase 5 (continued): channel tiers, model info, model plaza (phase5-api.md).
// ---------------------------------------------------------------------------

/** A channel relative to the requesting user: own → shared → platform (routing order). */
export type ChannelTier = 'own' | 'shared' | 'platform'

export interface ModelCapabilities {
  vision: boolean
  tools: boolean
  reasoning: boolean
  embedding: boolean
  rerank: boolean
  /** phase7 §1: image generation model (`/v1/images/*`). */
  imageGeneration: boolean
  /** phase9 §1: speech recognition (`/v1/audio/transcriptions`, `/v1/audio/translations`). */
  audioInput: boolean
  /** phase9 §1: speech synthesis (`/v1/audio/speech`). */
  audioOutput: boolean
  /** phase14: legacy text completions (`/v1/completions`, FIM via `suffix`); false when an older backend omits it. */
  completions: boolean
}

export type ModelCapability = keyof ModelCapabilities

/** Display information for a logical model (`/api/admin/model-info`, models.manage). */
export interface ModelInfo {
  /** Logical model name (primary key). */
  model: string
  /** ≤100; '' = show the model name. */
  displayName: string
  /** ≤1000, plain text. */
  description: string
  /** ≤50, e.g. "DeepSeek". */
  vendor: string
  /** ≤10 tags, each ≤20. */
  tags: string[]
  contextWindow: number | null
  maxOutput: number | null
  capabilities: ModelCapabilities
  /** Hidden from every plaza (still callable). */
  hidden: boolean
  /** Ascending; default 0. */
  sortOrder: number
  version: number
  updatedAt: string
}

/** `PUT /api/admin/model-info/{model}` body: create (no version) or update (with version). */
export interface ModelInfoInput {
  displayName: string
  description: string
  vendor: string
  tags: string[]
  contextWindow: number | null
  maxOutput: number | null
  capabilities: ModelCapabilities
  hidden: boolean
  sortOrder: number
  version?: number
}

/** Client protocols a plaza model can be called with. */
export type PlazaProtocol = 'openai.chat' | 'openai.responses' | 'anthropic.messages' | 'openai.embeddings' | 'rerank' | 'openai.images' | 'openai.audio' | 'openai.completions'

/** Current sell price (settlement currency, per 1M tokens); `null` on the model = not priced (free). */
export interface PlazaPrice {
  inputPerM: string
  outputPerM: string
  cacheReadPerM: string | null
  cacheWritePerM: string | null
  /** Fixed fee per request (per-call pricing); null / absent when 0 (or on older backends). */
  perRequest?: string | null
  /**
   * NOT pinned by the contract for the plaza: shown when the backend includes the
   * phase7 image prices (per output image / per 1M image input tokens).
   */
  perImage?: string | null
  imageInputPerM?: string | null
  /** phase9: the backend always includes the four audio prices (null when unset; absent on older backends). */
  audioInputPerM?: string | null
  audioOutputPerM?: string | null
  perMinute?: string | null
  perMCharacters?: string | null
  /** phase8 §3: time-of-day periods of the current price version. */
  schedule?: PriceSchedulePeriod[] | null
  scheduleTimezone?: string
  /** Multiplier in effect right now ("1" outside every period). */
  currentMultiplier?: string
  /** phase10 §1: context-length tiers, resolved (inheritance applied) and × the group multiplier. */
  tiers?: PlazaPriceTier[] | null
}

/**
 * phase10 §1: a resolved plaza tier. `cacheReadPerM` / `cacheWritePerM` null = 0;
 * `imageInputPerM` / `audioInputPerM` null = this tier's `inputPerM`, `audioOutputPerM`
 * null = this tier's `outputPerM`.
 */
export interface PlazaPriceTier {
  aboveInputTokens: number
  inputPerM: string
  outputPerM: string
  cacheReadPerM: string | null
  cacheWritePerM: string | null
  imageInputPerM: string | null
  audioInputPerM: string | null
  audioOutputPerM: string | null
}

export interface PlazaModel {
  model: string
  displayName: string
  description: string
  vendor: string
  tags: string[]
  contextWindow: number | null
  maxOutput: number | null
  capabilities: ModelCapabilities
  protocols: (PlazaProtocol | string)[]
  price: PlazaPrice | null
  /** Active plans covering the model (a plan with no models covers every model). */
  plans: { id: string, name: string }[]
}

/** Measurements of a model on platform channels; null = nothing measured. */
export interface PlazaHealthStats {
  /** Successes ÷ (successes + platform-side failures), 0–1. */
  availability: number | null
  /** Mean time to first token of successful streams. */
  ttftMs: number | null
  tokensPerSecond: number | null
}

export interface PlazaModelHealth extends PlazaHealthStats {
  model: string
  /** Oldest first; null = no requests. */
  buckets: (PlazaHealthStats | null)[]
}

/** `GET /api/plaza/health`: the last two hours. `from` is null while unavailable. */
export interface PlazaHealth {
  windowSeconds: number
  bucketSeconds: number
  from: string | null
  updatedAt: string | null
  items: PlazaModelHealth[]
}

/** `GET /api/plaza/mine` item: every model the user can call, with channel tiers. */
export interface MyPlazaModel extends PlazaModel {
  /** Usable channels per tier. */
  sources: { own: number, shared: number, platform: number }
  /** `free`: own or shared channels exist (used first, not billed; falling back to platform bills `price`). */
  billing: 'free' | 'platform'
  /** Valid subscription covering the model (the one expiring first). */
  subscription: { id: string, planName: string } | null
  /** phase8 §1.1: list price before the group multiplier (`price` already includes it). */
  basePrice?: PlazaPrice | null
  /** The user's group multiplier (decimal string). */
  priceMultiplier?: string
}

/**
 * `currency` of the plaza responses. The contract does not pin its shape; the
 * system-info object form and a bare ISO code are both accepted (see lib/plaza.ts).
 */
export type PlazaCurrency = { code: string, symbol?: string, decimals?: number } | string

export interface PlazaResponse<T extends PlazaModel = PlazaModel> {
  items: T[]
  currency: PlazaCurrency | null
}

// ---------------------------------------------------------------------------
// Round 6: notifications, alerts & upstream balances (phase6-api.md).
// ---------------------------------------------------------------------------

export type NotificationEventType
  = | 'admin.message'
    | 'wallet.balance_low'
    | 'wallet.credited'
    | 'subscription.expiring'
    | 'subscription.expired'
    | 'quota.near_limit'
    | 'quota.exhausted'
    | 'model.price_changed'
    | 'model.removed'
    | 'model.added'
    | 'key.expiring'
    | 'channel.unhealthy'
    | 'channel.recovered'
    | 'channel.auth_failed'
    | 'upstream.balance_low'
    | 'plugin.pending_approval'
    | 'account.status_changed'
    | 'subscription.quota_reset'
    | 'subscription.extended'
    | 'account.group_changed'
    | 'limit.spend_near'
    | 'limit.spend_reached'
    | 'channel.share_invited'
    | 'reset_card.issued'

export type NotificationSeverity = 'info' | 'warning' | 'critical'

/** In-app notification (§4). */
export interface AppNotification {
  id: string
  type: NotificationEventType | string
  severity: NotificationSeverity | string
  title: string
  body: string
  /** Console path (`/console/...`) or absolute URL; null = none. */
  link: string | null
  data: Record<string, unknown> | null
  readAt: string | null
  createdAt: string
}

export type WebhookFormat = 'json' | 'feishu' | 'dingtalk' | 'wecom' | 'slack'
export type DigestMode = 'off' | 'daily'

export interface EventChannels {
  email: boolean
  webhook: boolean
  inApp: boolean
}

/** `GET/PUT /api/notifications/preferences` (§3). */
export interface NotificationPreferences {
  /** `address: null` = the account email from the identity provider. */
  email: { enabled: boolean, address: string | null, verified: boolean }
  webhook: { enabled: boolean, url: string | null, secretSet: boolean, format: WebhookFormat }
  events: Partial<Record<NotificationEventType | string, EventChannels>>
  thresholds: { walletBalanceLow: string }
  digest: DigestMode
  /** IANA time zone. */
  timezone: string
  version: number
  /**
   * NOT in the contract: if the backend reports whether SMTP is configured, the email
   * section is disabled up front (otherwise inferred from a 409/422 of the verify call).
   */
  smtpConfigured?: boolean
}

/** Result of `POST /api/notifications/webhook/test` (shape not pinned by the contract). */
export interface WebhookTestResult {
  ok: boolean
  error?: string | null
  statusCode?: number | null
  latencyMs?: number | null
}

export interface SmtpTestResult {
  ok: boolean
  error?: string | null
}

/** `GET /api/alerts/summary` (§5). */
export interface UpstreamBalance {
  runwayHours?: number
  channelId: string
  channelName: string
  currency: string
  total: string
  available: boolean
  threshold: string | null
  low: boolean
  checkedAt: string
}

export interface AlertsSummary {
  channels: { total: number, healthy: number, degraded: number, down: number }
  balances: UpstreamBalance[]
  recent: AppNotification[]
}

export type KeyUsageRange = '24h' | '7d' | '30d' | 'all'

/** Token usage of one API key (model requests only); inputTokens excludes cache tokens. */
export interface KeyUsageTokens {
  requests: number
  inputTokens: number
  cacheReadTokens: number
  cacheWriteTokens: number
  outputTokens: number
  reasoningTokens: number
  /** input + cache read + cache write + output. */
  totalTokens: number
  charge: string
}

/** Accumulated usage (GET /api/stats/usage), kept after the logs are cleaned up. */
export interface UsageRow extends KeyUsageTokens {
  errors: number
  rejected: number
  images: number
  cacheHitRate: number | null
  /** Usage covered by plans. */
  quotaCharge: string
  /** Only with stats.all. */
  cost: string | null
}
export interface UsageDay { date: string }
export interface UsageHistory {
  from: string
  to: string
  totals: UsageRow
  daily: (UsageRow & UsageDay)[]
  byModel: (UsageRow & { model: string })[]
  byKey: (UsageRow & { keyId: string | null, keyName: string | null })[]
}

export interface KeyUsage {
  keyId: string
  range: KeyUsageRange
  /** null for range=all. */
  from: string | null
  to: string
  totals: KeyUsageTokens
  byModel: (KeyUsageTokens & { model: string })[]
}
