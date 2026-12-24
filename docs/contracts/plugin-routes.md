# 契约：插件自注册路由

> 状态：**已实现**，`raw` 路由默认关闭。决策与取舍见 [ADR-0012](../adr/0012-plugin-routes.md)。
> §1–§12 为阶段 1，§13 为阶段 2，阶段 3 见 [plugin-route-handlers.md](plugin-route-handlers.md)。manifest 的其他字段见 [phase2-api.md](phase2-api.md)。

## 1. 示例

一个同时支持 Responses 和视频生成的插件：

```jsonc
{
  "id": "vendor.example",
  "name": "Example",
  "version": "1.0.0",
  "sdk": 1,
  "extends": "openai.responses",
  "permissions": { "network": ["api.example.com"], "secrets": ["apiKey"] },
  "defaults": { "baseUrl": "https://api.example.com/v1" },
  "routes": [
    { "base": "openai.responses" },
    {
      "base": "raw",
      "method": "POST",
      "path": "/v1/videos",
      "upstreamPath": "/videos",
      "model": "/model",
      "stream": "never",
      "text": ["/prompt"],
      "usage": "perRequest",
      "task": { "kind": "video", "create": "/id" }
    },
    {
      "base": "raw",
      "method": "GET",
      "path": "/v1/videos/{id}",
      "upstreamPath": "/videos/{id}",
      "task": { "kind": "video", "lookup": "id" }
    }
  ]
}
```

以 `/` 开头的字段位置都是 JSON Pointer（RFC 6901），与界面绑定的写法一致。

## 2. 原生基类

| `base` | 客户端地址 | 默认上游路径 | 默认鉴权 |
| --- | --- | --- | --- |
| `openai.chat` | `POST /v1/chat/completions` | `/chat/completions` | `bearer` |
| `openai.responses` | `POST /v1/responses` | `/responses` | `bearer` |
| `anthropic.messages` | `POST /v1/messages` | `/v1/messages` | 沿用 Anthropic 渠道的规则 |

- 上游路径接在渠道 `baseUrl` 之后。
- 基类路由只能写 `base`、`upstreamPath` 和 `auth`。`auth` 可取 `bearer`、`x-api-key` 或 `header:<名称>`，网关据此写入 `apiKey`。
- `base` 与 `extends` 不同时，`upstreamPath` 和 `auth` 必填。例如 OpenAI 的 `baseUrl` 通常带 `/v1`，Anthropic 的不带，默认值不能混用。
- `extends` 新增 `openai.responses`，渠道类型仍为 `openai`。
- 现有 Hook 对原生基类照常生效。

### 2.1 `routes` 与 `extends` 的关系

- **没有 `routes`**：行为与现在完全相同；`extends: "openai.responses"` 视为只声明了同名基类。
- **有 `routes`**：渠道原生支持的对话协议以列表为准，`extends` 只决定渠道类型和默认鉴权。
  列表里只有 `raw` 时，该渠道不参与三个对话入口的选路。
- Embeddings、Rerank、图片和音频入口不受 `routes` 影响。
- `routes` 不能与 `protocol: "custom"` 同时使用。只含计费的插件不能声明 `routes`。

### 2.2 选择上游协议

1. 模型指定了 `upstreamProtocol` 时使用指定的协议。该协议必须在原生列表中，否则保存渠道时报错。
2. 渠道原生支持客户端协议时直通。
3. 否则转换到转换步数最少的原生协议；步数相同时取 `routes` 中靠前的一项。

渠道之间的排序规则不变：转换步数仍是现有排序中的一个因素，不会越过渠道归属、优先级和路由规则。

## 3. `raw` 路由

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `method` | 是 | `GET`、`POST`、`DELETE` |
| `path` | 是 | 客户端地址，规则见 §4 |
| `upstreamPath` | 是 | 上游地址，只能引用 `path` 中的参数；声明了 `model` 时还可以引用 `{model}`，其值为映射后的上游模型名 |
| `model` | 与 `task.lookup` 二选一 | `/model`（请求体）、`path:<参数>` 或 `fixed:<模型名>` |
| `stream` | `POST` 必填 | `never`、`always`，或请求体中布尔字段的位置 |
| `text` | `POST` 必填 | 供管控审核的文本位置列表；确实没有文本时写 `[]` |
| `usage` | 使用 `model` 时必填 | 见 §6 |
| `task` | 否 | 见 §7 |
| `query` | 否 | 允许转发的查询参数名，未列出的参数会被丢弃 |
| `forwardHeaders` | 否 | 额外转发的请求头，限制见 §8 |
| `auth` | 否 | 同 §2，默认取自 `extends`；`none` 见处理函数契约 |
| `retry` | 否 | `safe`（默认）或 `always`，见 §5 |
| `handler` | 否 | 改写请求或响应的 JS 函数，见 [处理函数契约](plugin-route-handlers.md) |

- 阶段 1 的请求体只支持 JSON，其他类型返回 415；大小沿用现有的请求体上限。
- 每个插件最多 32 条路由。
- 用户请求的模型名仍须在渠道的模型映射中。`fixed:` 的模型名也一样，这样权限、定价和统计才能照常工作。
- 映射后的上游模型名写回 `model` 所指的位置：请求体按 JSON Pointer 替换，路径则通过 `upstreamPath` 的 `{model}` 替换。
- 声明的位置沿途出现重复的 JSON 键时返回 400，避免网关和上游读到不同的值。
- `fixed:` 路由不使用路由规则中的后备模型。
- 没有声明 `handler` 的 `raw` 路由不执行任何 JS；所有 `raw` 路由都不运行 `transformRequest` 和 `signRequest`。声明了这些 Hook 的插件可以有 `raw` 路由，但发布时给出警告。

路径参数作模型名的例子（Gemini 原生接口）：

```jsonc
{
  "base": "raw",
  "method": "POST",
  "path": "/v1beta/models/{model}:generateContent",
  "upstreamPath": "/v1beta/models/{model}:generateContent",
  "model": "path:model",
  "auth": "header:x-goog-api-key",
  "stream": "never",
  "text": ["/contents", "/systemInstruction"],
  "usage": {
    "inputTotal": "/usageMetadata/promptTokenCount",
    "cacheRead": "/usageMetadata/cachedContentTokenCount",
    "output": ["/usageMetadata/candidatesTokenCount", "/usageMetadata/thoughtsTokenCount"]
  }
}
```

客户端仍用 `Authorization: Bearer` 或 `x-api-key` 传网关 Key。`x-goog-api-key` 和 `?key=` 暂不接受，因此 Gemini 官方 SDK 需要改请求头才能使用。

## 4. 地址与冲突

**格式**：以 `/` 开头，至少两段，第一段必须是固定文本，最长 200 个字符。每段是固定文本，或 `{参数}` 加可选的固定后缀（如 `{model}:generateContent`）。
参数只匹配一段；解码后不超过 256 个字符，不能包含 `/`、`\`、控制字符，也不能是 `.` 或 `..`；拼到上游地址时重新编码。

**保留地址**，注册时拒绝：

- `/api`、`/console`、`/login`、`/models`、`/join`、`/benefits`、`/dashboard`、`/healthz`、`/readyz`、`/metrics`、`/assets`、`/.well-known` 及其下级地址；
- 控制台为旧书签保留的一级地址（如 `/channels`、`/billing`）；
- 核心已注册的方法和地址，包括 `/v1/models`。三个对话入口只能通过原生基类声明。

保留列表在 Go 中维护，并用测试对照核心路由和前端路由，防止前端新增页面后遗漏。

**同一地址多个插件**：方法和地址模板相同时，`model`、`stream` 以及 `task` 的 `kind`、`create` / `lookup` 必须一致；参数名不同视为同一模板。
上游地址、用量、文本位置和鉴权可以不同，它们在选定渠道之后才使用。

**匹配优先级**：固定文本优先于参数。例如 `/v1/videos/list` 优先于 `/v1/videos/{id}`。两个模板无法分出先后时视为冲突。

**检查时机**：审批版本和启用渠道时，与其他已启用**平台渠道**固定的插件版本比较（审批时不与同一插件比较），冲突返回 `409 plugin_route_conflict` 并列出对方的插件和版本。
重建路由表时再检查一次；仍有冲突则保留原来生效的声明，不启用后来的路由，并告警。

## 5. 请求处理

```
核心路由 → 插件路由表 → 控制台页面 / 404
              │
              ▼
鉴权 → 读取模型（或查任务归属） → 模型权限与限流 → 选渠道
    → 管控 → 改写模型名 → 转发 → 流式写回并读取用量 → 结算与日志
```

- 路由表由**已启用渠道固定的插件版本**生成，不使用“最新版本”。渠道或插件变化时整表原子替换，请求路径上不加锁；正在处理的请求继续使用开始时的声明。
- `/v1/` 下未匹配的地址仍返回现有的 `unknown endpoint` 错误。
- 地址存在，但用户没有可用渠道时，返回与“模型不可用”相同的错误。
- `raw` 不参与协议转换。只有注册了该方法和地址、并映射了该模型的渠道才是候选。
- 会话粘滞、熔断、并发限制和超时沿用现有渠道设置；粘滞规则中依赖请求协议的部分不对 `raw` 生效。
- 请求日志记录地址模板而不是实际地址，避免把任务编号写入统计维度。

**换渠道重试**：`raw` 的 `POST` 可能产生费用或创建任务，默认 `retry: "safe"`，
只有连接未建立，或上游明确返回 401、403、429 时才换渠道。已发出后超时或返回 5xx 时，直接把错误返回客户端，同一渠道内的短重试（ADR-0011）也不执行。
确认重复执行无害的接口可以写 `retry: "always"`，使用现有重试规则。

## 6. 用量与计费

`usage` 有两种写法：

- `"perRequest"`：按模型价格中的单次费用收取。
- 对象：声明各项用量的位置。值为一个位置，或需要相加的位置列表。

| 键 | 含义 |
| --- | --- |
| `input` | 输入 token，不含缓存部分 |
| `inputTotal` | 输入 token，包含缓存部分；网关减去 `cacheRead` 和 `cacheWrite`。与 `input` 二选一 |
| `output` | 输出 token，包含推理部分 |
| `cacheRead` / `cacheWrite` | 缓存读取 / 写入 |
| `images` / `audioSeconds` / `characters` | 图片数 / 音频秒数 / 字符数 |

- 流式响应逐个解析 SSE 事件的 `data`，每个位置取最后一次出现的值，不累加。
- 上游没有返回用量时不估算（ADR-0006），日志标记“缺少用量”，只收取单次费用。
- 只有上游返回 2xx 时才计费。
- 声明 `perRequest` 的模型没有设置单次费用时会变成免费请求，管理员路由列表会列出这些模型。

## 7. 异步任务

创建请求带有 `task.create`：响应为 2xx 时，网关从该位置取出任务编号并保存归属。后续请求使用 `task.lookup` 指定路径参数，直接转到创建任务的渠道，不重新选路，也不换渠道。

`task.kind` 把创建和查询关联起来，同一插件内必须成对出现，格式为 `[a-z][a-z0-9_-]{0,31}`。

- **权限**：只有创建任务的用户可以访问，且当前 Key 必须仍有该模型的权限。其他情况一律返回 404，不透露任务是否存在。
- **计费**：创建时收费；`task.lookup` 请求不计费，但计入频率限制和日志。任务失败不自动退款。
- **渠道停用或删除**：返回 503，并说明原渠道不可用。渠道改了插件版本时使用当前版本的声明；当前版本没有对应路由则同样返回 503。
- **保存失败**：上游任务已经创建，所以照常返回响应，另加响应头 `X-OmniGate-Compat-Warnings: task_not_tracked`，并重试一次、记录告警。
- **限制**：带 `task.create` 的路由必须是 `stream: "never"`。

新增迁移 `00044_plugin_tasks`（PostgreSQL 与 SQLite 各一份）：

| 列 | 说明 |
| --- | --- |
| `id` | 主键 |
| `user_id`、`key_id`、`channel_id` | 归属 |
| `kind`、`external_id` | 任务类型和上游编号，编号最长 256 个字符 |
| `model` | 创建时用户请求的模型名 |
| `created_at`、`expires_at` | 默认保留 30 天，由后台任务清理 |

`(user_id, kind, external_id)` 唯一。同一用户的编号重复时以最新的渠道为准，并记录告警。

## 8. 安全

插件路由与控制台同域名，以下限制由网关强制执行，插件不能关闭：

| 方向 | 规则 |
| --- | --- |
| 请求 | 不转发 `Cookie`、`Authorization`、`x-api-key`、`Host`、`Forwarded`、`X-Forwarded-*` 和逐跳请求头；`forwardHeaders` 也不能包含它们 |
| 请求 | 只接受网关 Key，不认控制台登录状态 |
| 响应类型 | 只允许 `application/json`、`text/event-stream`、`application/octet-stream`、`audio/*`、`video/*` 和 `image/*`（不含 SVG）；其他类型返回 502 |
| 响应头 | 只保留 `Content-Type`、`Content-Length`、`Content-Disposition`、`Retry-After` 和请求编号；丢弃 `Set-Cookie`、`Location` 等其他响应头 |
| 响应头 | 固定加上 `X-Content-Type-Options: nosniff` 和 `Content-Security-Policy: default-src 'none'; sandbox` |
| 跳转 | 不跟随上游 3xx，也不返回给客户端，按上游错误处理 |
| 出站 | 沿用 `permissions.network` 和内网地址防护 |

`raw` 路由阶段 1 只对平台渠道生效。其他渠道仍可使用同一插件的原生基类，路由列表会标明未生效的原因。

### 8.1 管控

网关按 `text` 收集字符串，组成一条用户消息，再交给现有的管控检查。指向对象或数组时，递归收集其中的字符串，跳过 `data:` 开头的内容和过长的 base64。

命中管控规则范围的渠道，如果路由声明了 `text: []`，请求返回 `403 moderation_unsupported`，不会绕过审核直接转发。`GET`、`DELETE` 和任务查询没有请求文本，不受此限制。

### 8.2 审批

现有的自动批准只比较 `permissions`，不足以发现路由变化。因此权限差异要增加路由项：

- 每条 `raw` 路由显示为 `route:POST /v1/videos → /videos`，任何字段变化都算新增权限；
- 原生基类只在增加、修改 `upstreamPath` 或 `auth` 时显示；
- 删除路由不需要审批；
- 审批页面列出每条路由的用量、文本和任务声明，并对 `text: []` 单独提示。

## 9. 控制面

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/admin/gateway/routes` | 当前路由列表：方法、地址、来源（核心或插件）、提供该路由的渠道和版本、是否生效及原因 |
| POST | `/api/admin/gateway/routes/dry-run` | 试运行一个请求，不联系上游，见 [plugin-route-handlers.md §6](plugin-route-handlers.md) |
| GET | `/api/plugins/{id}/versions/{versionId}` | 响应的 manifest 增加 `routes`，权限差异包含路由项 |

系统设置新增 `gateway.pluginRoutesEnabled`，默认关闭，只控制 `raw` 路由。匹配请求时检查，关闭后停用（包括任务查询），其他实例最多延迟 5 秒，不影响原生基类和现有插件。

路由写在 manifest 中，发布时由服务端校验。旧版本网关会因未知字段拒绝这类插件，不会静默忽略。

## 10. 边缘节点

- 三个原生基类沿用现有的边缘流程。上游地址和鉴权头由主节点下发，插件修改 `upstreamPath` 或 `auth` 不需要更新边缘节点。
- `/v1/` 下的 `raw` 路由由边缘节点转给主节点处理。
- `/v1/` 以外的 `raw` 路由在边缘地址上返回 404，只能通过主节点访问。

## 11. 实现位置

| 位置 | 改动 |
| --- | --- |
| `internal/plugin/routes.go`（新增）、`manifest.go` | `routes` 解析与校验、`openai.responses`、路由差异 |
| `internal/plugin/service.go` | 自动批准改用包含路由的差异；审批时检查冲突 |
| `internal/channel/routes.go`（新增）、`registry.go` | 随快照生成路由表；`Dialect` / `Supports` 按原生列表判断；路由级鉴权 |
| `internal/gateway/raw.go`、`jsonptr.go`、`tasks.go`（新增） | `raw` 请求处理、用量读取、任务归属 |
| `internal/gateway/gateway.go`、`internal/app/app.go` | `/v1` 未匹配时和控制台页面之前查询路由表 |
| `internal/app/plugin_routes.go`（新增） | 管理员路由列表 |
| `internal/app/cors.go` | 数据面允许 `DELETE` |
| `migrations/{postgres,sqlite}` | `00044_plugin_tasks` |
| `web/src` | 审批页的路由差异、管理员路由列表、设置开关 |

## 12. 验收

1. 没有 `routes` 的现有插件行为不变，现有测试全部通过。
2. 两个插件注册同一地址，按模型、优先级和权重分到不同渠道，用户地址不变。
3. 渠道同时声明三个基类时，三种客户端都直通；只声明 Responses 时，另外两种走转换。
4. 保留地址、入口声明不一致和无法排序的模板都会被拒绝；只改 `usage` 的新版本也需要审批。
5. 上游返回 HTML、SVG、`Set-Cookie` 或跳转时，客户端都收不到。
6. 用户 B 查询用户 A 的任务得到 404；重启后任务仍能找到原渠道。
7. `safe` 模式下，上游返回 500 或超时后不会向第二个渠道发请求。
8. 管控范围内 `text: []` 的请求不会到达上游。
9. 并发请求期间反复更新渠道，竞态检测通过，每个请求始终使用同一份声明。
10. 路由表为空时，现有入口的耗时没有可测量的变化；没有 `handler` 的 `raw` 直通全程不创建 JS 运行时。
11. 迁移在 PostgreSQL 与 SQLite 上都通过。

## 13. 直通与流式（阶段 2）

以下改动对全部对话入口生效，不限于插件路由。

### 13.1 请求体按字节替换

协议相同的直通请求只替换需要改动的顶层字段（`model`、`stream_options` 等），其余字节原样保留：键的顺序、空白和字符转义都与客户端发送的一致。
以前会重新编码整个请求体，键会按字母排序。顶层出现重复的键时仍使用旧办法（以最后一个为准）。

### 13.2 流式合并写出

一次从上游读到多个完整事件时，全部写入后只刷新一次。只有缓冲区里已经有下一个完整事件时才推迟刷新，不使用定时器，因此不增加延迟，客户端收到的字节也不变。

### 13.3 客户端断开后补读用量

系统设置 `gateway.disconnectDrainSeconds`，0–300，**默认 0**，即保持现有行为：客户端断开后立即停止上游请求，只按当时已报告的用量计费。

设为大于 0 时，流式响应已经开始输出后客户端断开，网关继续读取上游，直到结束或达到该时长，用来取得最终用量：

- 日志仍记为 499，但会按上游报告的完整用量收费，因此开启后用户主动中断的请求可能变贵。
- 继续读取期间不写给客户端，占用的并发名额也不释放；断开后的内容不进入管控记录。
- 还没有输出就断开的请求照旧立即停止，不计费。
- 停止服务时立即结束补读。
- 适用于 Chat、Responses、Messages、Completions 和 `raw` 的 SSE 响应，边缘直连同样生效（需更新边缘节点）；`custom` 协议、图片和音频不适用。

### 13.4 自动 `cache_control`

渠道设置 `autoCacheControl`，**默认关闭**。Chat 或 Responses 请求转换到 Anthropic 协议时，客户端没有办法标记缓存位置。开启后网关在以下位置加上 `{"type":"ephemeral"}`：

- 最后一段系统提示；没有系统提示时为最后一个工具；
- 最近两条用户消息的最后一个内容块。

Anthropic 的缓存写入比普通输入贵 25%，后续命中才便宜，因此只适合多轮对话较多的渠道。客户端直接使用 Messages 协议时不做任何改动。
