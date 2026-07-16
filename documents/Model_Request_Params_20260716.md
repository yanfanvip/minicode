# 模型请求参数配置

- 日期：2026-07-16
- 设计稿：`docs/superpowers/specs/2026-07-16-model-request-params-design.md`

## 概述

设置 → 模型列表中，每个模型可配置上游 API 请求参数（采样与自定义字段）。参数按模型 ID 持久化在 `model_preference.request_params`，仅在 Agent `RunLoop` 主链路生效。

## 使用

1. 打开 **设置 → 模型**
2. 在模型行点击 **配置**（位于「设为默认」左侧）
3. 在动态表格中编辑 key / 类型 / value，或「添加字段」
4. 保存；清空全部有效行并保存可恢复系统默认

预填常用项：`temperature`、`top_p`、`min_p`、`frequency_penalty`、`presence_penalty`。

## API

- `GET /models` → 每条可含 `requestParams`
- `POST /models/preference` → 可选 `requestParams`  
  - 省略：不改已有参数  
  - `{}`：清空  
  - 非空对象：整体替换

## 合并规则

- 未配置时不传采样参数（含 `frequency_penalty` / `presence_penalty`），由上游默认
- 配置后写入请求 JSON；其余自定义 key 一并合并
- 禁止覆盖：`model` / `messages` / `tools` / `stream` 等核心字段
- 值类型：string | number | string[]
