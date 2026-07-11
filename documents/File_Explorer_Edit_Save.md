# File Explorer Edit Save

## 背景

文件浏览页面原本只支持预览工作区内文本文件。本次调整允许用户直接修改可预览文本文件，并通过保存按钮或 `Ctrl+S` 写回工作区文件。

## 范围

- 支持已存在的文本文件编辑与保存。
- 文件树允许展开 `.minicode`，用于查看其下级文件。
- 二进制文件、目录、超过预览大小上限的文件仍不可编辑。
- 路径仍通过工作区路径解析校验，禁止目录穿越。

## 前端设计

- `FileExplorerProvider` 维护当前编辑内容、按路径保存的未保存草稿、dirty 文件集合和保存状态。
- 文件内容变更后：
  - 文件树中文件名前出现黄色提示点。
  - 文件查看器标题栏显示黄色提示点。
  - 右上角显示保存按钮。
- `Ctrl+S` 会阻止浏览器默认保存页面行为，并触发当前文件保存。
- 文件处于 dirty 状态时，外部变更轮询不会覆盖用户草稿。

## 后端接口

新增 `PUT /api/files/content`：

```json
{
  "path": "relative/path.txt",
  "content": "new content"
}
```

响应为文件 `stat` 信息，用于刷新前端大小和修改时间。

## 测试

- `go test ./internal/files ./internal/server`
- `npm run build`（`web/`）
