# 思考模式与 Provider 预设

- 确认日期：2026-07-04
- 范围：Chat / Agent / Plan 输入框思考模式、Provider 预设、用户消息重试

## 1. Provider 预设

`provider_type` 扩展为内置预设 + 自定义协议类型，无需 DB 迁移。

预设创建时需选择端点类型（按量 / Coding Plan / Token Plan 等）并填写 API Key；Base URL 可修改。`provider_id` 固定为 `custom/{preset}`。

### 默认服务商列表

| 类别 | provider_type | 显示名 | 端点选项 |
|---|---|---|---|
| 云大厂 | bailian | 阿里云百炼 | 按量、Coding Plan、Coding Plan（国际）、Token Plan（团队版） |
| 云大厂 | tencent | 腾讯云 | 混元按量、TokenHub、Token Plan |
| 云大厂 | huawei | 华为云 | MaaS OpenAI（国内/香港）、MaaS V1 |
| 云大厂 | volcengine | 字节方舟 | 按量、Coding Plan |
| 云大厂 | qianfan | 百度千帆 | 按量、Coding Plan |
| 模型原厂 | minimax | MiniMax | 全球 / 国内（按量与 Token Plan 同 URL） |
| 模型原厂 | zhipu | 智谱 | 按量、Coding Plan |
| 模型原厂 | mimo | 小米 MiMo | 按量、Token Plan（中国/新加坡/欧洲） |
| 模型原厂 | stepfun | 阶跃星辰 | OpenAI 兼容 |
| 多模态原厂 | sensenova | 商汤 SenseNova | OpenAI 兼容（积分） |
| 多模态原厂 | iflytek | 讯飞星辰 | 按量、Token Plan、Coding Plan |
| 运营商 | ctyun | 天翼云 | wishub-x1 / TokenHub-x6（可按控制台修改） |
| 运营商 | chinamobile | 中国移动 | MoMA / 九天 |
| 运营商 | unicom | 中国联通 | 元景 MaaS |
| 基础软件 | datacanvas | 九章云极 | Coding Plan |
| 自定义 | openai_compat / ollama / anthropic_compat | 自定义 | 用户填写 |

旧版预设 id（`qwen`、`deepseek`、`ollama`、`anthropic`）仍可在后端解析，但不再出现在添加表单中。

## 2. 思考模式（ephemeral）

### 请求字段

`reasoningMode`: `none` | `low` | `medium` | `high`

- 仅随 `POST /session/{id}/prompt`、`/retry`、`/plans/{id}/prompt`、`/retry` 传递
- **不写入 DB、不 localStorage 缓存**
- 前端 Context 内 signal，页面刷新重置为 `none`（思考默认关闭）

### UI 形态

| provider_type | 选择器 |
|---|---|
| bailian, minimax, mimo, anthropic | 开关（关/开） |
| deepseek, volcengine, qianfan, zhipu, openai_compat 等 | 等级（关/低/中/高） |

### API 映射

| 类型 | off | on / low~high |
|---|---|---|
| openai_compat（自定义） | `reasoning: {effort: "none"}` | `reasoning: { effort }` |
| bailian / qwen | `enable_thinking: false` | `enable_thinking: true` |
| deepseek | `thinking: {type:disabled}` | `thinking: {type:enabled}` + `reasoning_effort` |
| volcengine（字节方舟） | `thinking: {type:disabled}` | `thinking: {type:enabled}` + `reasoning_effort` |
| minimax | `thinking: {type:disabled}` | `thinking: {type:adaptive}` |
| mimo | `thinking: {type:disabled}` | `thinking: {type:enabled}`（Chat Completions 仅开关） |
| ollama | `reasoning_effort: "none"` | `reasoning_effort: level` |
| tencent（腾讯混元） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| huawei（华为云） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| qianfan（百度千帆） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| zhipu（智谱） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| stepfun（阶跃星辰） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| sensenova（商汤） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| iflytek（讯飞星辰） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| ctyun（天翼云） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| chinamobile（中国移动） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| unicom（中国联通） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| datacanvas（九章云极） | `reasoning_effort: "none"` | `reasoning_effort: level` |
| anthropic | `thinking: {type:disabled}` | `thinking: {type:enabled, budget_tokens:8192}` |

模型不支持思考时错误原样返回，不自动降级。

## 3. 用户消息重试

- `POST /session/{sessionID}/retry` body: `{ messageId, model?, reasoningMode?, ... }`
- `POST /plans/{planID}/retry` 同上
- 删除该 user message **之后**的所有 message/parts，保留 user message，重新 RunLoop

## 4. 关键文件

- 后端预设：`internal/provider/presets.go`
- 思考映射：`internal/provider/reasoning.go`
- 路由：`internal/server/session_routes.go`, `plan_routes.go`, `provider_routes.go`
- 前端选择器：`web/src/components/reasoning-mode-selector.tsx`
- 设置页：`web/src/pages/settings/models.tsx`
