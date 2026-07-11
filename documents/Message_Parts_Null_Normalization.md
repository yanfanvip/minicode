# Message Parts Null Normalization

## 背景

会话消息加载时可能遇到历史数据或异常数据返回 `parts: null`。前端消息渲染链路期望 `parts` 是数组，直接读取 `.length` 时会抛出：

```text
Cannot read properties of null (reading 'length')
```

## 修复

- 在 `web/src/api/client.ts` 的消息 API 边界归一化响应：
  - `getMessages`
  - `getMessagesAfter`
  - `getMessagesAround`
  - `getMessage`
  - plan 对应消息接口
- 若响应中的 `items` 或 `parts` 不是数组，则转换为空数组。
- 在 `MessageItem` 渲染层增加局部防护，避免脏数据直接中断页面渲染。

## 验证

- `npm run build`（`web/`）
