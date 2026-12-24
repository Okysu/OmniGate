package plugin

import "encoding/json"

// customRouteTemplate is the editor's "自定义路由" template: an asynchronous
// video API and a streaming endpoint with handlers
// (plugin-route-handlers.md), with a test case for every stage.
func customRouteTemplate(id, name string) map[string]string {
	manifest := map[string]any{
		"id": id, "name": name, "version": "0.1.0", "sdk": SDKVersion,
		"description": "自定义路由示例：虚构的 Acme 视频与故事接口（替换为真实上游的接口）。",
		"extends":     BaseChat, "entry": "src/index.ts",
		"defaults":     map[string]any{"baseUrl": "https://api.example.com/v1", "models": []any{}},
		"permissions":  map[string]any{"network": []string{"$baseUrl"}, "secrets": []string{"apiKey"}, "schedule": []string{}},
		"capabilities": map[string]any{}, "hooks": []string{}, "uiContributions": []any{},
		"routes": []any{
			map[string]any{"base": BaseChat},
			map[string]any{
				"base": BaseRaw, "method": "POST", "path": "/v1/videos", "upstreamPath": "/generate", "model": "/model", "stream": StreamNever,
				"text": []string{"/prompt"}, "usage": "perRequest", "task": map[string]any{"kind": "video", "create": "/taskId"},
				"handler": map[string]any{"name": "videos", "on": []string{StageRequest, StageResponse}},
			},
			map[string]any{
				"base": BaseRaw, "method": "GET", "path": "/v1/videos/{id}", "upstreamPath": "/tasks/{id}",
				"task":    map[string]any{"kind": "video", "lookup": "id"},
				"handler": map[string]any{"name": "videos", "on": []string{StageResponse}},
			},
			map[string]any{
				"base": BaseRaw, "method": "POST", "path": "/v1/stories", "upstreamPath": "/stories", "model": "/model", "stream": StreamAlways,
				"text": []string{"/prompt"}, "usage": map[string]any{"input": "/usage/in", "output": "/usage/out"},
				"handler": map[string]any{"name": "stories", "on": []string{StageEvent}},
			},
		},
	}
	mj, _ := json.MarshalIndent(manifest, "", "  ")
	return map[string]string{
		"manifest.json":              string(mj) + "\n",
		"src/index.ts":               customRouteSource,
		"README.md":                  "# " + name + customRouteReadme,
		"tests/create-request.json":  routeTestRequest,
		"tests/create-response.json": routeTestResponse,
		"tests/story-events.json":    routeTestEvents,
	}
}

const customRouteReadme = `

自定义路由插件：在网关域名上注册自己的地址，并调整上游的请求和响应格式。

- ` + "`POST /v1/videos`" + ` 创建任务，按次计费；` + "`GET /v1/videos/{id}`" + ` 查询任务，只有创建者能访问。
- ` + "`POST /v1/stories`" + ` 流式输出，按 token 计费。

鉴权、限流、选渠道、管控、计费和任务归属都由网关按 manifest 中的声明处理，处理函数只改写格式：
用量和任务编号取自上游的原始响应，管控文本取自客户端的原始请求。

上游格式与客户端一致的路由请删掉 ` + "`handler`" + `，网关会直接转发，不执行 JavaScript。

发布后需要管理员审批，并在系统设置中打开“插件路由”。上线前可以在同一页用“试运行”查看将发往上游的请求。
`

const customRouteSource = `import { definePlugin } from "@omnigate/plugin-sdk"

const STATUS: Record<string, string> = { WAITING: "queued", RUNNING: "in_progress", DONE: "completed", ERROR: "failed" }

export default definePlugin({
  routes: {
    videos: {
      // Client format → upstream format. The gateway adds the channel key.
      request(req) {
        const { model, prompt, seconds } = req.body
        return { body: { model, input: { text: prompt, duration: seconds ?? 5 } } }
      },
      // Creating and querying a task answer in the same format.
      response(res) {
        const t = res.body
        return { body: { id: t.taskId, object: "video", status: STATUS[t.state] ?? "queued", url: t.result?.url ?? null } }
      },
    },
    stories: {
      event(ev, ctx) {
        if (ev.data === "[DONE]") return ev
        const chunk = JSON.parse(ev.data)
        if (chunk.text === undefined) return null // e.g. a usage-only event
        ctx.state.index = (ctx.state.index ?? 0) + 1
        return { event: "story.delta", data: { index: ctx.state.index, delta: chunk.text } }
      },
    },
  },
})
`

const routeTestRequest = `{
  "name": "创建视频：改写请求",
  "route": "videos",
  "stage": "request",
  "request": {
    "method": "POST",
    "path": "/generate",
    "headers": { "Content-Type": "application/json" },
    "body": { "model": "acme-video", "prompt": "一只猫", "seconds": 8 },
    "model": "acme-video"
  },
  "expect": { "output": { "body": { "model": "acme-video", "input": { "text": "一只猫", "duration": 8 } } } }
}
`

const routeTestResponse = `{
  "name": "创建视频：改写响应",
  "route": "videos",
  "stage": "response",
  "response": { "status": 200, "body": { "taskId": "t-1", "state": "WAITING" } },
  "expect": { "output": { "body": { "id": "t-1", "object": "video", "status": "queued" } } }
}
`

const routeTestEvents = `{
  "name": "故事：改写流式事件",
  "route": "stories",
  "stage": "event",
  "events": [
    { "data": { "text": "从前" } },
    { "data": { "usage": { "in": 3, "out": 1 } } },
    { "data": { "text": "有座山" } },
    { "data": "[DONE]" }
  ],
  "expect": {
    "output": [
      { "event": "story.delta", "data": "{\"index\":1,\"delta\":\"从前\"}" },
      { "event": "story.delta", "data": "{\"index\":2,\"delta\":\"有座山\"}" },
      { "event": "", "data": "[DONE]" }
    ]
  }
}
`
