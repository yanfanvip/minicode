# Agent 请求捕获测试脚本

`agent_request_recorder.go` 模拟 MiniCode 当前 Agent 的 OpenAI 兼容上游，并记录：

- **请求**：完整 URL、脱敏后的 Headers、原始 body、JSON 解析结果、字段类型结构
- **返回**：原始 SSE 流、每个 `data:` JSON 的结构、工具调用数量/名称、finish reason、usage
- - 日志默认写入 `source/test/logs/`

对应程序链路：

1. `internal/agent/loop.go` 构造 `provider.StreamRequest` 并调用 `StreamChat`
2. `internal/provider/openai.go` 发送 `POST {base}/chat/completions`
3. 请求体包含 `model/messages/tools/stream=true`；MiMo 思考关闭时还会有 `thinking.type=disabled`
4. 返回按 OpenAI SSE 解析 `choices[].delta.tool_calls[]`

## 一、纯本地模拟（推荐先跑通）

启动固定响应服务，不访问真实 MiMo：

```bash
cd source
LISTEN_ADDR=127.0.0.1:8080 \
MODEL=mimo-v2.6-flash \
REASONING_MODE=none \
TOOL_CALL_COUNT=3 \
LOG_DIR=test/logs \
go run ./test/agent_request_recorder.go
```

将 MiniCode Provider Base URL 设为：

```text
http://127.0.0.1:8080/v1
```

随后发起一次会触发工具的回答。脚本默认返回 **3 个并行 `glob` tool calls**。

调整模拟规模：

```bash
TOOL_CALL_COUNT=20 go run ./test/agent_request_recorder.go
```

## 二、转发并记录真实 MiMo

脚本会将程序发来的原始请求和真实上游 SSE 双向落盘：

```bash
cd source
LISTEN_ADDR=127.0.0.1:8080 \
UPSTREAM_URL=https://api.xiaomimimo.com/v1 \
UPSTREAM_API_KEY='实际 API Key' \
LOG_DIR=test/logs \
go run ./test/agent_request_recorder.go
```

MiniCode Base URL 仍配置为：

```text
http://127.0.0.1:8080/v1
```

API Key 建议只通过 `UPSTREAM_API_KEY` 传入，脚本不会把 Header 中的认证值写入日志。

## 参数

| 变量 | 默认值 | 说明 |
|---|---|---|
| `LISTEN_ADDR` | `127.0.0.1:8080` | 捕获服务监听地址 |
| `LOG_DIR` | `test/logs` | 日志目录（相对启动时工作目录） |
| `MODEL` | `mimo-v2.6-flash` | 固定响应的模型名 |
| `REASONING_MODE` | 空 | 仅记录用，固定响应不依赖 |
| `TOOL_CALL_COUNT` | `3` | 固定响应返回的并行工具数，范围 1–100 |
| `UPSTREAM_URL` | 空 | 设置后进入转发模式，例如 `https://api.xiaomimimo.com/v1` |
| `UPSTREAM_API_KEY` | 空 | 覆盖发往上游的 `Authorization` |
| `REQUEST_TIMEOUT_SECONDS` | `600` | 转发模式请求超时 |

## 日志文件

```text
test/logs/
├── requests/
│   └── 20260922-150405.123456-*.json
└── responses/
    ├── 20260922-150405.123456-*.sse
    └── 20260922-150405.123456-*.json
```

`requests/*.json` 示例字段：

```json
{
  "method": "POST",
  "url": "/v1/chat/completions",
  "headers": {"Authorization": ["[REDACTED]"]},
  "body": {"model": "...", "messages": [], "tools": [], "stream": true},
  "bodyStructure": {"messages": "[]interface {}", "tools.0.function": "..."}
}
```

`responses/*.sse` 是原始返回；`responses/*.json` 记录：

```json
{
  "mode": "fixed",
  "statusCode": 200,
  "sseChunks": 6,
  "toolCallCount": 3,
  "toolNames": ["glob"],
  "finishReason": "tool_calls",
  "structure": {"firstChunk": {}, "allChunkKeys": []}
}
```

## 一键验证

```bash
cd source
LOG_DIR="$(mktemp -d)" go run ./test/agent_request_recorder.go &
pid=$!
sleep 1
curl -sS -X POST http://127.0.0.1:8080/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"mimo-v2.6-flash","stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[]}' \
  -o /tmp/minicode-agent-recorder.sse
kill "$pid"
```

若返回 `data: ...` 并最终出现 `data: [DONE]`，即表示本地模拟可用。
