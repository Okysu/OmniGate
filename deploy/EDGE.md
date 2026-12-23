# OmniGate Edge 浙江节点试运行

主站继续使用 `https://gate.oky.su/v1`。浙江机器只运行 Edge 和 HTTPS 反向代理，使用同版本镜像。下面用外部端口 31234 举例，请替换为服务商实际分配的端口。

## 管理节点

东京主站升级后，用系统管理员账号进入「边缘节点 → 添加节点」。填写与 Edge 环境一致的节点 ID、密钥和对外 HTTPS Base URL，选择允许本地执行的渠道并保存。仅使用后台配置时主站不需要设置 OMNIGATE_EDGE_NODES。管理员界面只保存主站授权，节点机器上的身份和密钥仍应通过其本地环境配置。

- 配置使用主站密钥加密保存在 system_settings。编辑时留空沿用密钥。主站本进程保存后立即更新，其他主站实例约 3 秒内刷新。环境变量提供初始值，同 ID 的后台记录优先，删除后环境变量中的同名节点不会重新出现。
- 启用且通过探测的节点才在 API Keys 页展示。延迟为主站访问 Edge 并由 Edge 回连主站的完整 HTTPS 探测耗时，包含网络和处理时间。待补结算数为节点持久目录中未收到确认的文件数，可能包含刚完成的请求。离线或旧节点未返回签名计数时显示未知。
- 停用后不再接收新委派，保留探测和补单通道。下线时先停用、等待在途请求完成并确认队列归零，再删除。若密钥泄露直接撤销或更换，单独核对未结用量。
- 如通过环境变量预置节点，可参考下方 Master 小节。更新渠道地址后需在后台重新核对授权的主机名。带签名 Hook 或自定义协议的插件渠道不在选择列表。

## 共享 IPv4 接入

购买前查阅[七牛共享 IP 实例说明](https://developer.qiniu.com/las/13435/las-sharedIP-instance)。共享 IP 实例不能用于备案，也不支持绑定未备案域名。示例域名未验证能否接入，请先向七牛确认已有备案域名的接入条件。公网映射端口由平台分配。

1. 在七牛 LAS 控制台为实例的 TCP 443 添加公网映射。记录公网 IP 和实际外部端口。先向服务商确认域名接入、备案和业务限制，确认国内用户和东京主站均能访问映射端口。
2. 配置域名 A 记录指向共享公网 IP，使用 DNS-01 方式申请并自动续签域名证书。不要把用户 API Key 通过明文 HTTP 传输。
3. 浙江机器本地 HTTPS 代理监听 443，转发到 `127.0.0.1:8080`。保留查询串和探测头，关闭 SSE 缓冲、响应缓存，允许至少 64 MiB 的请求体。只信任实际反代地址，覆盖客户端提交的转发 IP 头。若端口映射无法保留真实来源 IP，暂缓开放依赖来源 IP 的 Key。
4. 东京主站为下方节点设置 `baseUrl`，必须是 HTTPS 地址并以 `/v1` 结束。省略则不展示。开放 `/internal/edge/v1/turn` 的 WebSocket 升级及 `/internal/edge/v1/settle` 的 HEAD、POST。保留节点认证头，禁止记录密钥及请求正文。共享 IP 的来源限制不能替代节点认证。
5. 登录后在 API Keys 页复制实际地址。主站按需向节点发起签名探测，节点回连主站验证认证，探测结果缓存 4 秒，API Keys 页面每 30 秒刷新。离线节点会从列表消失，已复制的地址不会自动切回主站。该探测无法验证每个模型、长连接或上游配额。
6. 测试大上下文、长时间 SSE、跨境 WSS 稳定性和流量用量。资源不足或出现补单积压时移除公开地址并将客户端切回主站，保留原节点 ID、密钥、渠道和结算入口直到队列清空。

## 压缩与带宽

先更新 Master（含控制台），再更新各 Edge。保留原节点 ID、密钥和补结算数据卷。旧节点没有监控数据，升级完成后再启用渠道压缩。

- 在「渠道 → 编辑 → 高级」按渠道打开「上游请求压缩（Gzip）」，默认关闭。先确认上游接受 gzip 请求体。Chat Completions、Responses 和 Messages 的 JSON 请求达到 1 KiB 且压缩后更小时才压缩。带签名 Hook、已有内容编码或正文摘要的请求跳过。上游拒绝 gzip 时请关闭该渠道开关。
- 客户端可用 `Content-Encoding: gzip` 上传压缩的 JSON，压缩前后都受请求大小限制。客户端通过 `Accept-Encoding: gzip` 接受压缩的 SSE，网关随事件刷新。上游开关不影响这两项。
- 「边缘节点」页面可见时每 5 秒刷新。上下行取 Linux 网络命名空间中非回环接口的收发字节差，按采样间隔折算为速率。Docker 默认网络下反映容器流量，使用主机网络时包含主机其他服务。首次采样或无法读取接口时显示「—」。
- 节省量按 Edge 进程启动以来客户端上传、节点直发上游、客户端 SSE 以及复用链路双向二进制正文的原始字节减 gzip 字节累计。短流可能为负。此值不计入 HTTP 头、TLS、复用帧头或未传输的正文，重启后重新累计。

## 补结算

- 容器使用命名卷 `edge-data`，默认目录 `/data/edge-outbox`。非容器部署可设 `OMNIGATE_EDGE_OUTBOX`。限制为运行用户可读写，每个节点独占一个持久目录。禁止在队列未清空时删除卷或移除解密所需的旧主密钥。
- 上游完成且有可计费用量后，节点会先落盘加密授权凭据与用量，再上报。收到主站结算确认才删除。启动时扫描一次，随后每 15 秒扫描超过 30 秒的记录。按请求 ID 去重，使用请求开始时的分组倍率和生效价格。保留价格历史，不要在积压期间删除价格。补单不会再次请求模型。
- 监控 pending-*.json 数量、最老文件年龄、磁盘空间，以及日志 edge receipt retained、edge receipt persistence failed 和 edge settlement reconciled。回补以资金及套餐流水为准，原请求日志可能仍显示断线。磁盘损坏、用量返回前被杀或写入和上报同时失败仍可能丢单。主站不可用时不接收新的离线调用。
- 节点的渠道多选留空时，允许当前和未来符合条件的渠道。选择后只允许指定 ID、协议和主机。管理 API 省略 allChannels 时按 channelIds 是否为空推断，显式传 false 时必须指定渠道。旧版环境变量仍须明确授权。HTTP 渠道在指定列表中用 http://主机[:端口] 表示，HTTPS 沿用主机[:端口]。客户端和主站仍通过加密链路访问节点。HTTP 上游会明文传输凭据和正文，推荐优先使用 HTTPS。
- 私有渠道默认关闭直连。渠道所有者在编辑页开启「允许 Edge 直连」后，仅使用获授权的节点入口时可直连。授权不会分享渠道，不改变自有渠道的计费。移出名单后回到主站，切换为共享或全局时清除私有授权。签名 Hook、自定义协议、模型回退仍由主站处理。
- 先升级 Master 再升级 Edge。Master 需要完整正文时，Edge 在同一连接内按密钥、路径和模型的摘要记住需求 60 秒。后续不超过 4 MiB 的请求可在元数据后立即发送正文，省一次索取。主站仍逐次鉴权和校验，需求消失或重连后恢复按需索取。客户端上传的 Gzip 不超过 1 MiB 且校验通过、确有压缩收益时，复用压缩数据回传。
- 只有 `transformRequest` 的插件（如 OpenDesign）可授权给 Edge。匹配已审核版本的 OpenDesign 可在新节点完成转换。其他转换插件由主站获取完整正文并执行 Hook，再将请求交给支持此模式的节点。旧节点不支持时由主站执行。大请求仍有跨境传输开销。OpenDesign 的模型映射请选 Responses。

## Deployment reference

Run the main application in Tokyo as before. Deploy the same version in Zhejiang with a separate API hostname. Leave the original hostname pointed at Tokyo. Clients opt in with `https://zj.gate.oky.su:31234/v1` and their current API key. Use the original endpoint to roll back immediately.

## Trust boundary

Use machines you control. The worker handles plaintext user requests, client credentials, authorized upstream headers and usage reports. Treat its secret as a privileged credential. Use a unique secret per worker, restrict the control route to its source IP at the reverse proxy, require TLS, and keep request headers and bodies out of proxy logs. Revoke a node by removing it and restarting the master. Rotate exposed upstream keys as well.

## Master

Generate a secret locally with `openssl rand -hex 32`. Replace the example channel UUID, authority and secret. Each key inside channels is a platform channel UUID, each value is its exact HTTPS host including an explicit port if present. Only the specified pairs can delegate execution. Store this as a single environment value in Tokyo.

```dotenv
OMNIGATE_NODE_MODE=master
OMNIGATE_EDGE_NODES=[{"id":"zhejiang-01","baseUrl":"https://zj.gate.oky.su:31234/v1","secret":"REPLACE_WITH_UNIQUE_RANDOM_SECRET","channels":{"00000000-0000-4000-8000-000000000001":"upstream.example.com"}}]
```

Restart the master. Enable WebSocket upgrades on `/internal/edge/v1/turn`. Preserve the Authorization and X-Omnigate-Node headers. The endpoint is absent when no nodes are configured. The master retains routing, request limits, billing reservations, subscription decisions, settlement, hosting shares and logs.

## Worker

In the deploy directory, copy `edge.env.example` to `edge.env` with mode 600. Set the same node ID and secret. The HTTPS master origin must always resolve to Tokyo. Supply the exact image tag containing this feature.

```sh
OMNIGATE_TAG=sha-REPLACE docker compose -f docker-compose.edge.yml up -d
curl -f http://127.0.0.1:8080/healthz
```

Terminate HTTPS at a local reverse proxy pointing to 127.0.0.1:8080. Disable SSE buffering and caching. Overwrite X-Forwarded-For with the verified client address. Set OMNIGATE_TRUSTED_PROXIES on the worker to the exact proxy peer CIDR. For pass-through traffic, configure the master to trust the worker's actual egress proxy where appropriate. Verify an IP-restricted key before opening traffic. Health checks report local liveness only.

## Request path and rollout checks

- The accelerated path handles authenticated HTTP POSTs for chat/completions, messages and responses under /v1. The worker opens one WSS turn to the master, sending request metadata, headers, session anchor and reservation estimates. A delegated worker converts the original body, calls the authorized HTTPS upstream and writes JSON or SSE directly to the client. It reports usage to the master over the same connection.
- A matching Jev rule, custom affinity extraction or model fallback may require fetching the original body. Master-side attempts, including private channels and signing plugins, fetch the body on demand. New peers negotiate omnigate.yamux.v1 on WebSocket and gzip binary payloads of at least 1 KiB only when smaller. Legacy peers retain single-turn WebSockets. Other /v1 endpoints and browser Origin requests use ordinary proxying. Optimized requests accept identity and gzip bodies. No console is served by the worker.
- Start with one channel and one test key. Compare the same prompt on both endpoints, then inspect the entry and execution nodes per attempt, request IDs, quota deltas, TTFT and stream completion. Check a blocked request and a non-delegated model. Measure client time separately, since the master log cannot measure final delivery to the client.
- Pilot limits are 16 simultaneous accelerated requests per worker, 64 MiB input (wire and decoded), at most two JSON uploads above 32 MiB per process, one hour per turn. Admission requires the master. No autonomous retry occurs after an ambiguous execution. Completed usage reports survive a control disconnect via the persistent outbox. Usage unavailable before a crash cannot be reconstructed. Reconcile upstream usage and reservations before expanding traffic. Drain clients before restarting either side.

## 一个 Edge 对接多个 Master

同一个域名可以按路径分流。示例中 A 的地址为 `https://gate-cn.yby.zone/v1`，B 的地址为 `https://gate-cn.yby.zone/b/v1`。反代必须同时转发 `/v1/*`、`/healthz`、`/b/v1/*`、`/b/healthz`，保留 Host 和完整路径，禁止将 B 的路径前缀剥离。不同域名也可直接省略 prefix。每个站点在各自的 Master 后台登记对应的 Edge Base URL、节点 ID 和独立密钥。

```dotenv
OMNIGATE_EDGE_HOST=gate-cn.yby.zone
OMNIGATE_MASTER_URL=https://gate.oky.su
OMNIGATE_NODE_ID=shanghai-01
OMNIGATE_EDGE_SECRET=<独立随机密钥A，至少32字符>
OMNIGATE_EDGE_EXTRA_MASTERS=[{"host":"gate-cn.yby.zone","prefix":"b","master":"https://gate.su.ki","id":"shanghai-01","secret":"<独立随机密钥B，至少32字符>"}]
```

仅部署一站时保留原配置即可。多站模式按 Host 精确匹配，忽略大小写和端口，未知入口返回 421。两站共用进程、16 个优化请求并发名额和网卡，独立维护连接池、压缩计数及结算。原站继续使用原队列根目录，附加站按 Master 地址和节点 ID 在其下创建独立子目录。切换地址、删除站点或更换密钥前先确认待补结算为零。不要对调主站与附加站。只将互相信任的站点部署在同一进程。

先升级各 Master，再更新 Edge。反代须保留 WebSocket 子协议头。每个站点预热两条长连接，优先在活动流较少的连接上开辟独立请求流。每 10 秒分别测量 RTT。健康探测使用独立 HTTPS 请求，因此节点在线时长连接也可能尚未建立。断开后后台自动重连，必要时由下次请求触发重连，已发出的请求不会自动重放。旧版本单请求连接不提供复用 RTT 和跨站压缩计数。

每次请求仍需 Master 鉴权、选路与额度预留。Edge 报告本机缓存的执行配置版本，Master 只对授权任务下发缺少的配置。上游凭证和结算票据仅跟随本次任务。已审核且编译内容匹配的 OpenDesign 1.1.5 请求转换可在 Edge 运行，其他版本回到主站执行 Hook。余额查询、签名和自定义协议仍在主站。请求日志的跨境调度为节点等待任务的时间减去主站已计时处理的时间，包含排队与传输，和独立心跳 RTT 分开。


### HTTP/2 双向流

升级 Master 后再更新 Edge。无需修改客户端地址或密钥。反向代理应允许同一条 `/internal/edge/v1/turn` 路径的流式 POST 和 WebSocket 升级，关闭请求和响应缓冲并保留鉴权头。Edge 预热时在独立的 TLS 连接上协商 HTTP/2，用 yamux Ping 验证双向通信，探测超时为 3 秒。失败时回退 WebSocket。预热尚未完成时，前台请求可以直接建立 WebSocket 连接。后台显示当前 HTTP/2 和 WS 连接数，探测成功不代表首字时间一定改善。已经发出的请求不会因切换协议而重放。


### 原生 QUIC（可选）

Master 从 Edge 的 HTTPS 心跳接收节点证书，主动连接节点 Base URL 主机的公网 UDP 端口。两个主站可以共用同一个 Edge 监听端口，每个站点使用自己的密钥和连接。客户端仍使用原来的 HTTPS Base URL。Master 需要能向 Edge 发送 UDP，节点域名应直接解析到支持该端口的服务器，普通 HTTPS 代理不会自动转发 QUIC。

1. 先更新 Master，再更新 Edge。Edge 设置 `OMNIGATE_EDGE_QUIC_ADDR=:4433`，Docker Compose 的 `ports` 保留原 TCP 映射，另加 `"4433:4433/udp"`。放行对应的云防火墙和主机防火墙端口，可按主站出口 IP 限制。未配置监听地址时不会启用 UDP。
2. 各 Master 的「边缘节点 → 编辑」选择「自动」，填入公网 UDP 端口（本例 4433）。默认留空。首次连接或配置更新请等一轮心跳（约 15 秒）。节点密钥只通过现有 HTTPS 认证使用，QUIC 通过 TLS 1.3 和绑定到会话的身份校验验证主站。节点证书随进程启动生成，有效期一年，持续运行时应在到期前滚动重启 Edge。
3. 确认后台显示 QUIC、平滑 RTT、活动流数。丢包率以该连接 Edge 发送方向的 QUIC 包统计，重传字节按最近流的重复 STREAM 数据区间估算，不含协议头。它们不代表双向公网账单。对照相同渠道、缓存比例、协议的 TTFT 和失败率后决定是否保留。
4. 自动模式优先使用已连通的 QUIC；尚未连通或开流失败时使用预热的 HTTP/2 或 WebSocket。链路失效检测需要时间，正在处理的请求不会自动重放。固定协议仅适合验证，对应协议不可用时新请求会失败。回滚时先在后台选自动并清空 UDP 端口，确认 TCP 链路正常再停止 UDP 监听。切换前尽量排空流量。

管理 API 的 `transport` 支持 `auto`、`quic`、`h2`、`ws`，`udpPort` 为整数，0 表示关闭 QUIC，固定 QUIC 时必须为 1–65535。WebSocket、HTTP/2 和 QUIC 共享每次请求的渠道授权复核、额度预留、用量上报及断线补结算。
