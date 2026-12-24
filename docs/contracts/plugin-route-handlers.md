# 契约：路由处理函数、内存存储与试运行

> 状态：**已实现**（ADR-0012 阶段 3）。路由声明的其他字段见 [plugin-routes.md](plugin-routes.md)。

## 1. 用途

`raw` 路由默认由 Go 直通，不执行 JS。上游的请求或响应格式与客户端不一致时，可以为单条路由声明处理函数，只在声明的环节执行 JS。

```jsonc
{
  "base": "raw",
  "method": "POST",
  "path": "/v1/videos",
  "upstreamPath": "/generate",
  "model": "/model",
  "stream": "never",
  "text": ["/prompt"],
  "usage": "perRequest",
  "handler": { "name": "videos", "on": ["request", "response"] }
}
```

```ts
export default definePlugin({
  routes: {
    videos: {
      request(req, ctx) {
        return { ...req, body: { model: req.body.model, input: { text: req.body.prompt } } }
      },
      response(res, ctx) {
        return { body: { id: res.body.taskId, status: "queued" } }
      },
    },
  },
})
```

- `name` 格式为 `[a-zA-Z][a-zA-Z0-9_]{0,40}`，多条路由可以使用同一个处理函数。
- `on` 至少一项，可取 `request`、`response`、`event`。声明了但代码没有实现时，发布失败。
- `event` 不能用于 `stream: "never"` 的路由。
- 没有 `handler` 的路由仍不创建 JS 运行时。
- `handler` 属于路由声明，新增或修改都需要审批。

## 2. 三个环节

同一请求的各环节在同一个运行时中依次执行，`ctx.state` 是该请求专用的对象，可以在环节之间传值。`ctx` 的其余内容与其他 Hook 相同。

### 2.1 `request(req, ctx)`

模型名改写之后、发送之前执行。

| 字段 | 说明 |
| --- | --- |
| `method` | 上游方法，只读 |
| `path` | 相对渠道 `baseUrl` 的地址，含查询参数，已填入参数 |
| `params` | 客户端地址中的参数，只读 |
| `headers` | 将发往上游的请求头，不含鉴权头 |
| `body` | 请求体；没有时为 `null` |
| `model` | 映射后的上游模型名，只读 |
| `stream` | 客户端是否要求流式，只读 |

返回 `{ path?, headers?, body? }`，省略的字段保持不变。

- `path` 只能是以 `/` 开头的相对地址，不能换主机，不能包含 `.` 或 `..` 段。
- `headers` 整体替换。`Host`、`Content-Length`、`Cookie`、逐跳请求头等会被忽略，不报错。值中可以使用 `og.secret()`。
- 默认由网关写入鉴权头，处理函数设置的同名请求头会被覆盖。路由写 `auth: "none"` 时网关不写鉴权头，由处理函数用 `og.secret()` 提供；`auth: "none"` 必须同时声明 `request`。
- 返回的 `body` 编码为 JSON；GET 路由不能返回 `body`。省略 `body` 时原字节不变；写成 `{ ...req }` 会重新编码，超过 2^53 的整数会丢失精度。

### 2.2 `response(res, ctx)`

只处理 2xx 的 JSON 响应。`res` 为 `{ status, headers, body }`，返回 `{ body }`。

### 2.3 `event(ev, ctx)`

处理每个 SSE 事件。`ev` 为 `{ event, data }`，`data` 是原始字符串（例如 `"[DONE]"`）。返回一个事件、事件数组，或 `null`（不发送）。返回的 `data` 可以是字符串或对象，对象编码为 JSON。

`[DONE]` 和只含注释的心跳不同：前者会交给处理函数，后者直接转发。

## 3. 不受处理函数影响的部分

以下内容始终由 Go 按声明处理，处理函数改不了：

- 鉴权、模型权限、限流、选渠道、重试和熔断。模型与管控文本读取自**客户端的原始请求**。
- 用量与任务编号读取自**上游的原始响应**，在 `response` / `event` 之前。
- 响应类型和响应头限制（plugin-routes.md §8）。
- 非 2xx 响应按现有规则分类，不经过处理函数。

处理函数可以改写请求体中的模型名，与现有的 `transformRequest` 相同，计费仍按网关选定的模型。因此审批时应检查 `request` 的代码。

## 4. 限制与错误

| 项 | 上限 |
| --- | --- |
| `request`、`event` 每次 | 50 毫秒 |
| `response` | 50 毫秒，每 64 KiB 响应体加 10 毫秒，最多 1 秒 |
| 单个请求的 JS 总时间 | 5 秒 |
| 输出大小 | 输入的 2 倍加 1 MiB，最多 80 MiB |

- `request` 出错时上游没有收到请求，返回 `plugin_error`，可以换渠道。
- `response` 出错时上游已经执行，按 `retry` 的规则处理；默认不换渠道，也不计费。
- `event` 出错时，还没有输出就返回错误，已经输出则中断连接，不计费。

## 5. 内存存储

`og.storage` 默认直接读写数据库。在权限中声明 `"mode": "memory"` 后改为内存读写：

```jsonc
"permissions": { "storage": { "maxKeys": 20, "maxBytes": 65536, "mode": "memory" } }
```

- 每个（插件，渠道）首次使用时整体载入，之后读写都在内存中完成，约每秒批量写回数据库，正常退出时写回剩余内容。
- 异常退出最多丢失约 1 秒的写入。
- 多实例部署时，其他实例的写入最多延迟 30 秒可见；同一个键以最后写回的为准。
- 需要立即持久化或多实例严格一致的数据（例如只能使用一次的刷新令牌）不要使用该模式。
- 键和值不能包含空字符（U+0000）。配额和错误信息与默认模式相同；没有声明 `mode` 的插件行为不变。

## 6. 试运行

`POST /api/admin/gateway/routes/dry-run`，需要 `settings:read` 权限。

```jsonc
{ "method": "POST", "path": "/v1/videos?trace=1", "headers": {}, "body": { "model": "video-1", "prompt": "…" } }
```

使用与正式请求相同的匹配、读取、选渠道和改写代码，但**不请求上游、不计费、不写日志、不改变熔断和会话粘滞**。
处理函数会真正执行，其中的 `og.fetch` 一律失败，`og.storage` 只在本次试运行中有效，密钥用占位文本代替。

返回：匹配的路由、模型、是否流式、供管控审核的文本，以及候选渠道列表。每个候选包含上游方法、地址、请求头（鉴权值已隐藏）、请求体、处理函数日志，或失败原因。
候选最多列出 20 个。以当前管理员的身份选渠道。系统设置中的插件路由开关关闭时也可以试运行，响应的 `enabled` 说明当前是否生效。

编辑器的测试用例可以写 `"route": "videos"` 和 `"stage": "request" | "response" | "event"`，输入分别放在 `request`、`response` 和 `events`。

## 7. 从 `protocol: "custom"` 迁移

`custom` 插件继续可用，不要求迁移。目前随项目分发的插件都没有使用它。适合迁移的情况：

| 上游 | 做法 |
| --- | --- |
| 兼容 Chat、Responses 或 Messages，只是地址或鉴权不同 | 改用原生基类，设置 `upstreamPath` 和 `auth`，删除全部协议 Hook |
| 兼容上述协议，只有少量字段不同 | 原生基类加 `transformRequest` |
| 有自己的接口，客户端也直接使用该接口 | `raw` 路由 |
| 有自己的接口，字段需要调整 | `raw` 路由加处理函数 |
| 私有协议，但客户端要用 Chat、Responses 或 Messages 访问 | 保留 `custom` |
| 流式响应不是 SSE（例如 JSON Lines） | 保留 `custom` |

Hook 的对应关系：`buildRequest` → `request`；`parseResponse` → `response`；`parseStream` → `event`（已按 SSE 事件切分，不需要自己缓冲）；`endStream` 和 `normalizeError` 没有对应项。

渠道类型会从 `custom` 变为 `openai` 或 `anthropic`，因此需要以新的插件编号发布，新建渠道验证后再停用旧渠道。编辑器模板“自定义路由”是一个可以直接修改的例子。

## 8. 边缘节点

`raw` 路由（含处理函数）在主节点执行：`/v1/` 下的请求由边缘节点转给主节点，边缘节点不下载插件代码，也拿不到密钥。`/v1/` 以外的路由只能通过主节点访问。
`raw` 路由的上游直连没有实现：处理函数、任务归属和响应限制都依赖主节点，等有实际的跨区流量需求再评估。
