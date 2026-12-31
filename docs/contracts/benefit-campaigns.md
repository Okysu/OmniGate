# 套餐库存与福利活动

套餐新增 `stock`（剩余库存，默认 `-1` 不限量，`0` 售罄）和 `hidden`
（默认 `false`，隐藏于 `/api/plans` 和余额购买目录）。每次余额购买、续费、
升级或活动套餐领取消耗一份库存，付款或发放失败会回滚。管理员开通、兑换已发行
的兑换码不消耗此销售库存。调整库存使用套餐现有的 `version` 乐观锁。

隐藏套餐不能直接通过余额购买接口购买，也不能作为折价升级的原套餐；管理员
仍可在套餐管理中查看和编辑。活动关联的套餐必须有效、隐藏且可叠加，每次领取
创建一份独立订阅。活动编辑器复用套餐编辑器，默认创建 7 天有效期的套餐。

## 活动中心

控制台的「活动中心」沿用福利列表、分享页和管理权限。先创建草稿，设置北京时间起点和库存，预览待发名单后发布。上线前请更新所有 Master 实例，旧实例不会校验新增的触发条件。回滚前先下线触发活动和使用新奖励类型的活动。

管理接口新增可选字段 `trigger`，与原有 `conditions` 同时校验。触发活动必须免费、指定开始时间，不与星火直邀条件混用。例子为每购买两次指定的补充包赠送一份隐藏套餐。

~~~json
{
  "title": "满载补给",
  "status": "draft",
  "startsAt": "2026-12-25T00:00:00+08:00",
  "endsAt": "2027-01-04T00:00:00+08:00",
  "stock": 100,
  "perUserLimit": 2,
  "trigger": {"kind":"new","count":2,"planIds":["替换为补充包 UUID"],"auto":true},
  "rewards": [{"type":"subscription","planId":"替换为隐藏且可叠加的额度包 UUID"}]
}
~~~

- `firstRecharge/recharge/totalRecharge` 使用正数字符串 `amount`，分别按首次、单笔、累计真实充值判定，包括余额兑换码到账和管理员调整余额时勾选「真实充值」的加款。累计每满一档获得一次，单笔每笔最多一次。赠送、未勾选的调账、返利和已冲正的手工充值不计入。升级到迁移 00053 之前的手工充值，以及事后在成长体系里补选的手工充值，只计入累计进度，当时已达到的档位视为已人工发放，不再自动补发，首次和单笔活动也不为其发奖。余额兑换码无法区分付费出售和免费分发。
- `firstPurchase/new/renew/upgrade/purchase` 按正金额订单统计首次付费、新购、续费、升级或全部购买。可指定 `planIds`，每 `count` 笔获得一次。统计当前工作区在活动期间的订单，首次资格校验关联工作区的全部历史，首次交易本身也要符合门槛。
- `active` 要求当前有效订阅在活动起点时已经生效。`continuous` 按同一有效订阅从 startsAt 起已过去的整天数判断，不把预付天数提前计入。首次和持有类、设置了同名互斥组 `exclusive` 的活动限领一次。互斥组内先到账者生效。已有领取记录后触发条件及起点锁定。
- `auto` 默认关闭。开启后约每分钟复核已提交的记录，每批每活动最多 50 人、每人一组。过往订单可在活动时间内通过设置起点回溯，未发奖励可自领或使用原有预览补发接口。请保留足够的领取时间，结束后停止发放。库存为组数预算，控制金额可用每组金额乘以库存。预览不预占库存。
- 新增组合奖励项 `extend`（quantity 为延期天数）和 `restore`（quantity 为上限百分比，kind 为可恢复金额规则 ID）。planIds 指定一个目标套餐，调整其最早到期的一份有效非分组福利订阅。回补最多清空已用，保留刷新时间，满额则整组暂不发放。`badge` 用 kind 指定徽章名，展示在当前工作区活动中心。独立 API 额度包使用原有隐藏可叠加套餐。
- `GET /api/benefits/claims` 增加 available（已达标且尚未领取的触发奖励次数）及 badges。自动发放和补发分别写入 activity.auto 和 activity.backfill 审计，与用户自领共用库存、领取记录和事务。

## 星火计划

管理员在「邀请返利 → 管理星火计划」中为每档创建一个独立活动，默认草稿。
设置 `conditions.minPaidInvitees` 为正整数表示有效直邀门槛，普通活动省略此字段。
仅支持免费、每人每档一次。已有领取后锁定门槛及奖励。不同活动分别发奖，
同一门槛重复创建并发布两个活动也会分别发放。发布前请核实适用的推广规则。

- `GET /api/billing/referral` 返回当前工作区的 `paidInvitees`。只计算历史上产生过正数到账返利的直接受邀人，按关联身份去重并排除自己。单纯注册、间接邀请及没有返利的充值不计入。活动起止时间约束发奖时间。
- 好友的充值和直接返利提交后，检查该邀请人所有已发布且在有效期内、尚未领取的档位。失败不影响充值。此前达标的用户也可从福利页领取，或由管理员补发。奖励不产生新的返利。自动发放审计为 `spark.auto`，记录触发充值者和实际收奖用户。
- 具有 `billing.manage` 权限的管理员可访问 `GET /api/admin/benefits/campaigns/{id}/spark`。返回版本、待发总人数、活动与套餐的有效库存、当前能否发放和最多 50 名候选人。草稿也能预览。已领取的关联工作区会一同排除。
- 对同一路径发送 POST，提交预览中的 `version` 和 `userIds`（1 至 50 项）。每位用户单独在事务内复核活动、条件、库存、领取上限，返回成功用户 ID 的 `granted` 数组与按 ID 列出原因的 `failed` 对象。成功写入 `spark.backfill` 审计。重新预览后可继续下一批。
- 自领、自动发奖和补发共用 `benefit_claims`。部署时须先更新所有后端实例，再发布星火活动。旧后端无法检查新增的直邀条件，回滚前须下线相关活动。

## 活动接口

| 接口 | 权限与用途 |
| --- | --- |
| `GET /api/public/benefits` | 公开的已发布活动列表 |
| `GET /api/public/benefits/{id}` | 分享页数据；草稿、下线活动返回 404 |
| `GET /api/benefits/claims` | `billing.own`，当前用户各活动领取次数 |
| `POST /api/benefits/campaigns/{id}/claim` | `billing.own`，领取或付费购买 |
| `GET /api/admin/benefits/campaigns` | `billing.manage`，完整活动配置 |
| `POST /api/admin/benefits/campaigns` | `billing.manage`，创建活动 |
| `PUT /api/admin/benefits/campaigns/{id}` | `billing.manage`，带 `version` 更新 |

活动字段：`title`、`description`（纯文本）、`status`（`draft/active/archived`）、
`rewards`（1–10 项奖励）、`price`（整组售价）、`stock`（整组库存）、
`perUserLimit`（默认 1，1–1000）、`startsAt`、`endsAt`、`conditions`。
所有金额为站点结算币种的十进制字符串；日期为 RFC3339，可空。

余额活动要求 `amount > 0`、`price = 0`、`planId = null`；套餐活动要求
`amount = 0`，使用活动售价（`0` 免费），与隐藏套餐的目录标价无关。

条件同时满足：`groupIds`、`userIds`（列表内任一项即可）、`registeredAfter`
（含边界）、`registeredBefore`（不含边界）、`minSpend`（默认 `0`）、
`requirePurchase`（默认 `false`，有正金额的 `plan_purchases` 记录）。
消费统计复用 `lottery_days` 的持久化模型消费，包含钱包和套餐扣费；购买套餐
本身不计入。公开接口只返回条件说明，不返回指定用户或用户组 ID 名单。

领取请求：`{"requestId":"UUID","expectedPrice":"0"}`。同一用户同一请求编号
重试返回原结果；跨活动复用编号返回冲突。活动状态、时间、条件、每人次数、
活动库存和套餐库存均在事务内校验。钱包扣款/余额奖励、订阅、库存和领取记录
同事务提交。已产生领取的活动不能改变奖励类型、关联套餐、奖励金额或价格，
需要另建活动；支持调整说明、时间、条件、剩余库存和每人次数。

分享路径为 `/benefits/{id}`，未登录可查看，领取时跳转登录并回到原活动。
活动管理入口位于 `/console/benefits`，有 `billing.manage` 权限时显示新建和管理按钮，使用弹窗完成配置，不设置独立管理路由；福利首页继续保留每日消费抽奖。

迁移 27 与 28 同时覆盖 PostgreSQL 和 SQLite。新增 `benefit_campaigns`、
`benefit_claims`，余额发放和付费流水复用现有账本，审计为 `benefit.save`、
`benefit.claim`；付费活动套餐同时写入 `plan_purchases`。

## 奖励组合与统一筛选（迁移 28）

新客户端写入 `rewards` 数组。支持单项或多项奖励，一次领取整组：

```json
{
  "rewards": [
    {"type":"balance","amount":"6.66"},
    {"type":"reset_card","kind":"weekly","quantity":1,"validDays":7,"planIds":[]},
    {"type":"lottery","quantity":5},
    {"type":"subscription","planId":"UUID"}
  ],
  "price":"0",
  "conditions": {
    "requireActiveSubscription":true,
    "quotaKind":"weekly",
    "excludePlanIds":["显式排除的套餐 UUID"]
  }
}
```

余额金额大于 0；重置卡及抽奖数量每项 1–100。重置卡有效天数 0–366，0 为长期有效，
从实际领取时计时；卡的 `planIds` 限制使用范围，与领取资格分别设置。
相同套餐不能重复出现在一组奖励中。包含套餐时允许收取一次整组售价，其他活动免费。
整组发放、扣款、库存与领取记录同事务，任意奖励失败全部回滚；请求重试返回相同整组结果。
多个套餐按 ID 排序锁定，付费金额均分归因到套餐购买记录，余数归首项，合计等于整组售价。
已领取后不能修改整组奖励或价格。旧版单项 `rewardType/amount/planId/reward` 请求继续兼容；
多项以 `rewardType=bundle` 保存，领取响应 `rewards` 含各项发放记录。
抽奖赠送来源记录在 `benefit_claims.lottery_chances`，可用次数为消费所得加活动赠送减去已抽次数，
可累积且支持现有连抽，不伪造每日消费记录。发卡不自动重置额度，使用卡保持原刷新时间。

条件共用 `subscription.AudienceFilter`，由福利、批量额度重置/调整/延期、重置卡发放和通知组合筛选复用。
接口 `POST /api/admin/billing/audience/preview`（`billing.manage`）返回：
`{users,subscriptions,sample:[{id,name}],truncated,asOf}`，用户去重，名单最多展示 50 位。
预估不写数据，反映当前条件的匹配人数，不扣除活动领取历史、库存和时间；实际领取重新校验全部限制。

可组合字段：`userIds/groupIds/planIds/excludePlanIds/sources`、`requireActiveSubscription`、
`excludeHiddenPlans`、`quotaKind`（空、`5h`、`weekly`、`both`，后者表示任一窗口）、
`registeredAfter/registeredBefore/minSpend/requirePurchase`。
列表内部取任一项，不同条件取交集；所有订阅条件须匹配同一份有效订阅（已开始、active、未到期），
窗口从订阅快照读取。正常且有 `billing.own` 的用户参与。
排除套餐完全由管理员显式选择，不依据可叠加属性或套餐名称推断加油包；某份订阅被排除，
用户仍可因另一份符合条件的订阅入选。兑换码来源不代表已付费；付费历史仍使用正金额购买记录。

批量操作使用 `target:{filter:AudienceFilter}`，发卡用 `target:{type:"filter",filter:AudienceFilter}`，
通知用 `target:{filter:AudienceFilter}`（需同时有 `users.write` 与 `billing.manage`）。
不能混用新旧字段。旧版通知用户列表与组列表仍取并集，空列表不会发送给所有人；新组合模式显式选择，空条件匹配所有正常且可使用账单的用户。
旧版显式订阅 ID 操作仍允许管理已停用用户；组合筛选与预估采用正常用户口径。

`verifiedPurchaseUserIds` 为管理员核实过真实付费的用户补充名单（最多 1000 个 UUID），
仅在 `requirePurchase=true` 时使用；资格为“存在正金额套餐购买记录，或在补充名单中”。
用于已核实的付费兑换码、历史迁移，不把所有兑换码自动视为付费，不新增或修改财务流水。
用户须存在，仍需满足其余全部条件；活动保存审计记录完整筛选条件以追踪人工确认。

## 年度报告

专题的 `layout` 为 `report` 时必须带 `report: {year, model?}`，访问者在 `/events/{slug}` 看到自己的年度回顾。发布、版本、展示时间与普通专题相同。`blocks` 只用来放礼物（`campaigns`），可以为空，领取条件仍由活动决定。

- 数据来自 `GET /api/stats/report`。请求日志清理时会把用量汇总到 `usage_daily` 和 `usage_hours`（迁移 00054），报告不受保留天数影响。升级前已清理的日期只有使用天数和消费。
- 文案默认内置，按个人数据挑选。填写 `model` 后，`POST /api/benefits/pages/{slug}/words` 用该平台模型撰写，每人每个专题成功一次后保存，最多尝试 3 次。发送的内容只有年度汇总数字和模型、客户端名称。返回中含有数据里不存在的数字的句子会被丢弃，改用内置文案。
- 海报在浏览器中绘制，不上传。图上没有费用，昵称可关闭。

## 专题封面生图

- `GET /api/admin/benefits/page-models` 返回可选的文本和生图模型。渠道不声明模型能否生图，列表中可能有不支持的模型。
- `POST /api/admin/benefits/images` `{model, prompt, size}` 经平台渠道生成一张图片并保存，返回的 `url` 可直接用作专题 `cover`。只接受 PNG、JPEG、WebP，最大 12 MB。`GET` 列出最近 24 张。
- 图片保存在数据库，由 `GET /api/public/benefit-images/{id}` 公开提供。
- 文案和生图调用不扣用户余额，也不写入请求日志，费用由平台渠道承担。
