# Notes Pagination Query

## 背景

笔记页面原本一次性加载当前工作区全部笔记，再在前端进行搜索过滤。笔记数量较多时，首次加载、渲染和搜索都会变慢。

## 修复

- `GET /api/notes` 改为分页查询，支持：
  - `page`：页码，默认 1。
  - `pageSize`：每页数量，默认 20，最大 100。
  - `q`：搜索关键字，匹配标题和原始查询。
- 前端 `NoteContext` 保存当前页数据、总数、页码、每页数量和搜索词。
- 笔记页面新增分页控件，支持首页、上一页、页码、下一页、末页和每页数量切换。
- 搜索输入使用 300ms debounce，请求服务端分页结果。

## 响应格式

```json
{
  "items": [],
  "total": 0,
  "page": 1,
  "pageSize": 20
}
```

## 验证

- `go test ./internal/note ./internal/server`
- `npm run build`（`web/`）
