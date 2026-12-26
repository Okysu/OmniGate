# Agent 工具兼容

Codex 等 Agent 使用 Responses API，并发送其他协议没有的内容：命名空间工具、自由文本的自定义工具、客户端工具搜索和 `client_metadata`。
网关在协议转换之前把它们改写为普通函数，再在响应中还原成客户端原来的形式。

代码：`server/internal/protocol/tools.go`（请求）、`tools_restore.go`（响应）。两者都只处理 Responses JSON，因此 Chat、Messages、
插件自定义协议和原生 Responses 上游共用同一套实现。

## 1. 转换规则

| 内容 | 发往上游 | 响应还原 |
| --- | --- | --- |
| `{"type":"namespace","name":"collaboration","tools":[…]}` | 每个工具一个函数，名称为 `collaboration__spawn_agent`；命名空间说明附在第一个工具上 | `namespace` + `name`，并带 `encrypted_function_args: []` |
| `custom` 工具（如 `apply_patch`） | 只有一个字符串参数 `input` 的函数；语法约束写入说明 | `custom_tool_call`，`input` 为原始文本 |
| `tool_search`（`execution: client`） | 名为 `tool_search` 的函数 | `tool_search_call`，`arguments` 为对象 |
| 输入中的 `additional_tools`、`tool_search_output.tools` | 合并到 `tools` 并去重；名为 `functions` 的命名空间等同没有命名空间 | — |
| 历史 `function_call`（带命名空间）、`custom_tool_call`、`tool_search_call` 及其输出 | 使用同一映射改写，已不再声明的工具也一样 | — |
| `tool_choice` 指定工具 | 改为映射后的函数名 | — |
| `tool_choice.type = allowed_tools` | 跨协议时只发送允许的工具，选择方式取其 `mode`。原生 Responses 在展开工具时同步更新允许列表 | 还原时过滤未获允许的函数和自定义工具调用 |
| `client_metadata` | 删除 | — |

名称规则：

- 只含字母、数字、`_`、`-`，最长 64 个字符。超长、含其他字符或与已有名称冲突时，截断并附加 8 位哈希。
- 客户端自己声明的普通函数从不改名，优先占用名称。
- 映射只由请求内容决定，多轮对话中保持不变，主站与 Edge 各自计算的结果一致。
- 还原时按完整名称查表，不按 `__` 拆分。模型漏写前缀时，只有该短名唯一才还原。
- 相同的重复定义合并；内容不同的重复定义保留第一个，并记录 `tools.duplicate`。

允许列表按本轮声明的工具和原始命名空间匹配。选择 `functions` 命名空间时，顶层函数和只在历史消息中出现的工具不会自动获得许可。
原生 Responses 渠道仅展开自定义工具时，保留命名空间，声明、历史调用和指定工具使用相同的名称。

Chat 并行调用按工具索引分别拼接参数。自定义工具的 `input` 以 `response.custom_tool_call_input.delta` 逐段输出，包含首个事件携带的参数。
因输出上限等原因中断、`input` 不完整的自定义调用不会发出完成事件，避免客户端执行半截内容。

## 2. 渠道设置

`config.toolCompat`，省略时全部为自动：

| 字段 | 取值 | 说明 |
| --- | --- | --- |
| `mode` | `auto` / `off` | `off`：不做任何改写，由 Key 的兼容模式决定 |
| `namespaces` | `auto` / `expand` / `off` | 自动：跨协议时展开。`expand`：原生 Responses 上游也展开 |
| `customTools` | `auto` / `expand` / `off` | 同上 |
| `webSearch` | `auto` / `drop` / `reject` | 自动：同协议直通，跨协议按兼容模式。`drop`：移除搜索工具及指向它的 `tool_choice`。`reject`：返回 400 |
| `clientMetadata` | `auto` / `drop` / `off` | 自动：跨协议时删除。`drop`：原生 Responses 上游也删除 |
| `models` | `{逻辑模型名: 上述字段}` | 按模型覆盖；`auto` 表示恢复自动。渠道没有的模型在保存时忽略 |

`webSearch` 对三种协议的服务端搜索都生效（Responses `web_search*`、Messages `web_search_*`、Chat `web_search_options`）。
Responses 的搜索策略也会检查命名空间、`additional_tools`、`tool_search_output.tools`、历史搜索调用和 `tool_choice`。
移除最后一个允许的搜索工具时，选择方式变为 `none`。名为 `web_search` 的普通函数不受影响。网关自身不执行搜索。

原生 Responses 上游默认**原样直通**，不改动工具和元数据。

## 3. 与兼容模式的关系

上表中的转换不丢失信息，`strict` 与 `lenient` 都会进行。搜索没有对应的函数形式：渠道未设置时，`strict` 返回 400，`lenient` 丢弃。

## 4. 诊断

转换结果写入 `X-OmniGate-Compat-Warnings` 和请求日志的 `compatWarnings`，以逗号分隔：

| 代码 | 含义 |
| --- | --- |
| `tools.namespace(collaboration:2 mail:1)` | 展开的命名空间与工具数 |
| `tools.custom(apply_patch)` | 转为函数的自定义工具 |
| `tools.tool_search(function)` | 工具搜索转为函数 |
| `tools.duplicate(name)` | 被忽略的重复定义 |
| `tool_choice(allowed_tools->tools)` | 可用范围改为只发送允许的工具 |
| `tools.web_search(dropped:channel_policy)` | 按渠道设置移除搜索 |
| `tools[].type=web_search` | 上游协议不支持而丢弃（`lenient`） |
| `client_metadata` | 已删除客户端元数据 |

代码中不含元数据的内容。每类最多列出 8 项，其余记为 `+N`。

## 5. Edge

策略随任务下发，由节点转换和还原（节点握手中的 `ToolsV1`）。旧版节点不能还原，主站收到完整请求后检查：含有需要转换的内容时由主站执行，其余请求仍由节点执行。升级节点后恢复直连。
