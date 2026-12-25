// Offline only. node scripts/new-year-2027.mjs snapshot.json > drafts.json
// Input: {year, plans, campaigns} from the admin API. Resolve $plan:N and
// $campaign:N with the IDs returned by creation in array order. Never change
// previously claimed campaigns. Reuse the four original Christmas records.
import { readFileSync } from 'node:fs'
import assert from 'node:assert/strict'

const { year, plans, campaigns } = JSON.parse(readFileSync(process.argv[2], 'utf8').replace(/^\uFEFF/, ''))
assert.equal(year.slug, 'new-year-2027')
assert.equal(year.live, 0)
const christmas = campaigns.filter((c) => c.title.startsWith('圣诞补给') && c.status === 'draft')
assert.equal(christmas.length, 4)
const { startsAt, endsAt } = christmas[0]
const source = plans.find((p) => p.name.startsWith('跨年蓄势 · 满 ¥30') && p.hidden)
assert(source.models.length && source.models.every((m) => /-(sol|astra)$/.test(m)))
const packs = [],
  drafts = []
const page = year.page
const section = (name) => page.blocks.find((b) => b.title === name)
const history = { ...section('跨年蓄势'), title: '岁末足迹', icon: 'star', defaultTab: false }
page.blocks.splice(page.blocks.indexOf(section('初见有礼')) + 1, 0, history)
for (const b of page.blocks) {
  if (b.kind === 'campaigns' && b.title !== '圣诞补给') b.ids = []
}
function add(group, title, stock, trigger, reward, description) {
  section(group).ids.push('$campaign:' + drafts.length)
  drafts.push({
    title: group + ' · ' + title,
    description,
    status: 'draft',
    trigger,
    rewards: [reward],
    stock,
    perUserLimit: 1,
    price: '0',
    conditions: {},
    startsAt,
    endsAt,
    version: 0,
  })
}
for (const [threshold, amount, stock] of [
  [10, 1.88, 10],
  [30, 3, 12],
  [50, 4, 8],
  [100, 9, 4],
  [200, 20, 1],
  [350, 34, 1],
]) {
  add(
    '跨年蓄势',
    '充值满 ¥' + threshold,
    stock,
    { kind: 'totalRecharge', amount: String(threshold), auto: true },
    { type: 'balance', amount: String(amount) },
    '活动期累计实际充值满 ¥' +
      threshold +
      '，自动发放钱包余额 $' +
      amount +
      '。各档可叠加，每档一次，送完即止。',
  )
}
const ids = []
for (const [name, amount, stock] of [
  ['Go', 1.28, 3],
  ['Plus', 2.28, 4],
  ['Pro', 4.28, 3],
  ['Flow', 4.28, 1],
  ['Max', 9.88, 1],
]) {
  const planIds = campaigns.find((c) => c.title === '长明计划 · 续费 ' + name).trigger.planIds
  assert.equal(planIds.length, 1)
  ids.push(...planIds)
  add(
    '长明计划',
    name + ' 续费礼',
    stock,
    { kind: 'renew', planIds, count: 1, auto: true, exclusive: 'NY2027-RENEW' },
    { type: 'balance', amount: String(amount) },
    '活动期续费 ' + name + ' 自动获得钱包余额 $' + amount + '。五档合计每人一次，升级不参加。',
  )
}
assert.equal(new Set(ids).size, 5)
add(
  '初见有礼',
  '新购 95 折',
  7,
  { kind: 'newDiscount', planIds: ids, count: 1, auto: false },
  { type: 'discount' },
  '新老用户新购 Go、Plus、Pro、Flow 或 Max 享 95 折，结算时最多减 $4.95。共 7 份，每人一次，续费和升级不参加。',
)
for (const [threshold, amount, stock] of [
  [30, 5, 25],
  [60, 10, 20],
  [100, 20, 15],
  [200, 35, 10],
  [350, 60, 2],
]) {
  const description =
    '开站至活动结束累计实际充值满 ¥' +
    threshold +
    '，可领取独立 GPT 额度包 $' +
    amount +
    '，到账起 14 天有效，仅限指定 Sol 和 Astra，按 1 倍扣额。各档可叠加，每档一次，先到先得。'
  const planId = '$plan:' + packs.length
  packs.push({
    name: '岁末足迹 · 满 ¥' + threshold + ' · $' + amount,
    description,
    stock,
    hidden: true,
    stackable: true,
    group: source.group,
    listPrice: null,
    duration: '14d',
    models: source.models,
    rules: [
      {
        id: 'total',
        label: '总额度',
        meter: 'charge',
        window: { kind: 'lifetime' },
        limit: String(amount),
        models: [],
        modelWeights: {},
      },
    ],
  })
  add(
    '岁末足迹',
    '累计满 ¥' + threshold,
    stock,
    { kind: 'totalRecharge', includeHistory: true, amount: String(threshold), auto: false },
    { type: 'subscription', planId },
    description,
  )
}
const sum = (rows, value) => rows.reduce((n, r) => n + r.stock * value(r), 0)
const wallet = sum(drafts, (c) => Math.round(Number(c.rewards[0].amount || 0) * 100))
const discount = sum(
  drafts.filter((c) => c.trigger.kind === 'newDiscount'),
  () => 495,
)
const quota = sum(packs, (p) => Number(p.rules[0].limit))
const cents = wallet + discount + (quota + 330 + 55) * 10
assert.equal(cents, 39941)
const table = page.blocks.find((b) => b.kind === 'table')
table.title = '五种参与方式 · 奖励与名额'
table.text = `活动 | 总份数 | 参与方式 | 奖励
圣诞补给 | 22 | 持有有效付费 GPT 月套餐 | GPT 额度包 $5–25（7 天）
跨年蓄势 | 36 | 活动期累计充值 | 钱包余额 $1.88–34 / 档
长明计划 | 12 | 续费指定套餐 | 钱包余额 $1.28–9.88
初见有礼 | 7 | 新购指定套餐 | 95 折，最多减 $4.95
岁末足迹 | 72 | 开站以来累计充值 | GPT 额度包 $5–60 / 档（14 天）`
page.blocks.find((b) => b.kind === 'faq').text =
  `钱包余额和 GPT 额度包有什么区别？|钱包余额可用于购买套餐和按量消费。GPT 额度包仅抵扣指定模型用量，不影响原套餐窗口。
两种充值奖励能一起拿吗？|可以。跨年蓄势仅统计活动期实际充值，自动发放。岁末足迹从开站算起，需手动领取。各档每人一次，库存独立，赠送余额不计充值。
现在购买能领圣诞补给吗？|领取时持有符合条件的有效付费月套餐即可，赠送套餐和分组福利不计。各档共享一次机会。`
console.log(
  JSON.stringify(
    {
      budgetCNY: cents / 100,
      packs,
      drafts,
      topic: { slug: year.slug, action: 'save', version: year.version, page },
    },
    null,
    2,
  ),
)
