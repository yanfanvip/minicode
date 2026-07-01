# 文件浏览（FileExplorer）

- 确认日期：2025-07-01
- 需求来源：MiniCode 代码文件浏览功能
- 相关分支/提交：feat/file-explorer

## 1. 背景与目标

为 MiniCode Web UI 提供 IDE 式只读文件浏览：懒加载目录树、语法高亮预览、与 Agent 会话联动（引用路径 / 询问 Agent）。

## 2. 范围与边界

**纳入：**

- 独立页面 `/files`
- 会话页右侧可折叠 `FileExplorerPanel`
- 只读 REST API（列表 / 读内容 / 文件名搜索）
- Agent 联动：引用路径填入 PromptDraft；询问 Agent 直接发送 prompt

**排除：**

- 在线编辑与写文件 API
- CallGraph 深链跳转（后续迭代）
- 图片预览（非 PDF）

## 3. 方案设计

### 后端

- 包：`internal/files` — 路径校验、单层列表、分页读取、搜索、skip 规则
- 路由：`internal/server/files_routes.go`
  - `GET /api/files/entries?path=`
  - `GET /api/files/stat?path=` — 轻量元数据（轮询变更检测）
  - `GET /api/files/content?path=&offset=&limit=&confirm=` — `confirm=1` 用于 >1MB 文件二次确认后加载
  - `GET /api/files/search?q=&limit=`

### 前端

- Context：`FileExplorerProvider`、`PromptDraftProvider`
- 组件：`FileTree`、`FileViewer`、`FileExplorerLayout`、`FileExplorerPanel`
- 页面：`web/src/pages/files.tsx`
- 会话集成：`web/src/pages/session.tsx` header 按钮 + 右侧面板

### 安全

- 所有请求 scoped 到 `resolveDir(r)` 工作区
- `ResolveWorkspacePath` 拒绝 `..` 穿越，并通过 `EvalSymlinks` 防止符号链接逃逸
- 二进制文件仅返回 metadata，不可预览
- 文本文件 >1 MB 需前端二次确认（`confirm=1`）后才返回内容；单文件预览上限 5 MB
- 打开文件时每 1 秒轮询 `/stat` 检测 `modTime`/`size` 变更并自动刷新
- 写操作仍走 Agent 工具 + 权限审批

## 4. 接口与契约

### FileEntry

```json
{
  "name": "routes.go",
  "path": "internal/server/routes.go",
  "isDir": false,
  "size": 4096,
  "expandable": false
}
```

### FileContent

```json
{
  "path": "internal/server/routes.go",
  "language": "go",
  "content": "package server\n...",
  "totalLines": 170,
  "offset": 0,
  "limit": 200,
  "truncated": false,
  "binary": false,
  "size": 4096
}
```

## 5. 配置与参数

| 参数 | 默认值 | 说明 |
|------|--------|------|
| MaxReadBytes | 512 KB | 超出返回 HTTP 413 |
| DefaultLineLimit | 200 | 与 Agent `read` 工具一致 |
| search limit | 50 | 文件名搜索最大结果数 |

## 6. 测试与验收

**单元测试：** `internal/files/path_test.go`

- 路径穿越拒绝
- nonExpandable 目录标记
- 二进制检测、分页、超大文件、搜索

**手动验收：**

- [ ] `/files` 懒加载目录树
- [ ] 语法高亮预览
- [ ] 文件名搜索
- [ ] 会话页打开右侧面板
- [ ] 「引用路径」填入输入框
- [ ] 「询问 Agent」发送 prompt
- [ ] 切换 workspace 后树重置

## 7. 变更记录

- 2025-07-01 初版实现 @AI
