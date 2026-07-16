# 模型请求参数可配置设计

- 日期：2026-07-16
- 状态：已实现
- 相关文件：`web/src/pages/settings/models.tsx`、`internal/session/model_store.go`、`internal/provider/{provider,openai,anthropic}.go`、`internal/agent/loop.go`

## 1. 背景与目标

当前主 Agent 循环对采样参数几乎不可配置：`frequency_penalty` / `presence_penalty` 硬编码为 `0.2`，`temperature` 未传，且完全不支持 `top_p` / `min_p` 及任意上游扩展字段。

目标：在设置 → 模型列表中，为每个模型提供参数配置入口；用户可通过动态表格自定义 key/类型/value，并在实际 LLM 请求中生效。

## 2. 决策摘要

| 项 | 选择 |
|----|------|
| 冲突策略 | 分区：内置采样 key 专用语义；其余为额外字段 merge；核心字段禁止覆盖 |
| 生效范围 | `RunLoop` 主链路（会话聊天、plan/build/breakdown 等）；标题生成、摘要压缩、probe/validate、记忆旁路不生效 |
| UI 形态 | 预填常用采样项 + 可继续添加任意字段 |
| 存储 | 扩展 `model_preference.request_params`（方案 1） |

## 3. 数据模型

### 3.1 DB

`model_preference` 新增列：

```sql
request_params TEXT NOT NULL DEFAULT ''
```

Goose 迁移；空字符串表示未配置。

### 3.2 JSON 形态（扁平）

```json
{
  "temperature": 0.7,
  "top_p": 0.9,
  "min_p": 0.05,
  "frequency_penalty": 0.2,
  "presence_penalty": 0.2,
  "stop": ["\n\n"]
}
```

- key = 上游 API 线级字段名（如 `top_p`，非 camelCase）
- 值类型仅：`string` | `number` | `string[]`
- 只持久化用户显式保存且有有效 value 的 key
- 按模型 ID（`model_preference.id`）存储；若尚无 preference 行，保存时 upsert

### 3.3 Go / API 字段

`session.ModelPreference` 与 `GET /models` 的模型项增加：

```go
RequestParams map[string]any `json:"requestParams,omitempty"`
```

空配置对外返回 `{}` 或省略均可；前端按「无 key」处理。

## 4. API

### 4.1 扩展现有接口

`POST /models/preference` body 增加可选：

```json
{
  "id": "provider/model",
  "providerId": "...",
  "displayName": "...",
  "enabled": true,
  "isCustom": false,
  "requestParams": { "top_p": 0.9 }
}
```

- 省略 `requestParams`：不修改已有参数列（保持原值）
- 传入 `{}`：清空自定义参数
- 传入非空对象：整体替换该模型的 `request_params`

`GET /models`：每条模型附带 `requestParams`。

不强制单独 `PUT /models/{id}/request-params`；若实现便利可加，非必须。

### 4.2 保存校验

- key 非空，匹配 `^[a-zA-Z_][a-zA-Z0-9_]*$`
- 禁止核心字段（大小写敏感，按下表）：  
  `model`, `messages`, `tools`, `stream`, `stream_options`, `system`, `metadata`, `input`, `max_tokens`, `max_completion_tokens`, `reasoning`, `reasoning_effort`, `thinking`, `enable_thinking`, `cache_control`
- 值类型仅 string / number / string[]（JSON number，含整数与浮点）
- 重复 key 拒绝
- 校验失败 → `400` + 明确错误信息

## 5. Provider 合并规则

### 5.1 StreamRequest

```go
RequestParams map[string]any `json:"requestParams,omitempty"`
```

由 `RunLoop` 在构建 `streamReq` 时，根据当前 `modelID` 从 globalDB 的 model preference 载入。

### 5.2 内置采样 key

`temperature`, `top_p`, `min_p`, `frequency_penalty`, `presence_penalty`

| 状态 | 行为 |
|------|------|
| 用户已配置该 key | 以用户值为准写入请求体 |
| 未配置 | 不传该字段，由上游默认 |

实现时：将 `RequestParams` 中的内置采样 key 写入 typed 字段或 JSON merge（OpenAI：`temperature`/`frequency_penalty`/`presence_penalty`；`top_p`/`min_p` 走 map merge）。Anthropic 仅有 `temperature` 的 typed 字段时，其余采样/额外字段同样走 merge。

### 5.3 额外字段与序列化

OpenAI / Anthropic：

1. 按现有逻辑填充 typed struct  
2. `json.Marshal` → `map[string]any`  
3. 将 `RequestParams` 中非核心、且尚未写入或需覆盖的 key merge 进去（内置采样已在步骤 1/覆盖后反映进 map 亦可；统一在 merge 层写采样 key 更简单）  
4. 再 `json.Marshal` 发送  

merge 层再次拒绝核心字段覆盖（防御）。

上游不认识的字段由其忽略或返回错误；产品不承诺全厂商兼容，UI 可简短提示「按该提供商 API 字段名填写」。

### 5.4 生效范围

| 场景 | 是否套用 |
|------|----------|
| `RunLoop`（聊天 / plan / build / breakdown / note 等） | 是 |
| 标题生成、compaction 摘要、probe、validate、memory 旁路等直接 `StreamChat` | 否 |

## 6. 前端 UI

### 6.1 入口

文件：`web/src/pages/settings/models.tsx` → `ModelRow`  

布局：模型名 … **[配置]** **[设为默认]** [移除?] [Toggle]  

「配置」在「设为默认」左侧。已有非空 `requestParams` 时显示小圆点提示。

### 6.2 弹窗

遮罩 modal（参考 `docindex.tsx` 的 `fixed inset-0 z-50`）。标题：`模型参数 · {model.name}`。

### 6.3 动态表格

列：Key | 类型 | Value | 删除  

- 打开时预填行：`temperature`, `top_p`, `min_p`, `frequency_penalty`, `presence_penalty`；已存值回填类型与 value  
- 类型：`字符串` | `数字` | `字符串数组`  
- 数组 value：可「添加 value」，每项可删  
- 「添加字段」追加空行  
- 切换类型清空该行 value  
- 核心保留 key：前端禁止选用并提示  

底部：取消 | 保存  

保存：只提交有有效 value 的行 → `POST /models/preference`（带上当前模型的 enabled/providerId/displayName/isCustom + `requestParams`）。全部清空并保存 = 传 `{}` 清除配置。

### 6.4 校验

与后端规则对齐；失败时行内或顶部提示，不关闭弹窗。

## 7. 测试

- Provider merge 单测：内置采样覆盖默认 penalty；额外字段写入；核心字段被拒绝；空 params 行为不变  
- Preference 存取：upsert / 清空 / GET 回显  
- 前端：保存、回填、数组编辑手动或组件级自测即可

## 8. 非目标

- 不提供全局（全提供商）默认采样配置  
- 不在 UI 做厂商能力探测（哪些字段合法）  
- 不改 localStorage 默认模型选择逻辑  
- 不强制布尔 / 对象类型（本期仅 string / number / string[]）

## 9. 变更清单（实现时）

1. Goose 迁移：`request_params`  
2. `ModelPreference` + store CRUD  
3. `POST /models/preference` / `GET /models`  
4. `StreamRequest.RequestParams` + openai/anthropic merge  
5. `RunLoop` 加载并注入  
6. `models.tsx` 配置按钮 + modal 表格  
7. API client 类型与调用  
8. 单测 + `documents/` 设计同步（实现完成后按项目规范归档说明）
