# CallGraph Default Key Node Overview

## 背景

CallGraph 页面原本默认加载全量节点和边。大型仓库中，全量数据会增加接口响应、浏览器内存和 D3 布局计算成本，导致页面打开缓慢。

## 修复

- 默认概览只加载前 300 个关键节点。
- 关键节点按连接度排序，连接度为入边与出边数量之和。
- 默认边集只返回这 300 个关键节点之间的边，避免画布渲染无关边。
- 顶部统计仍显示全量节点与边数量；当画布显示的是子集时，额外提示当前显示的关键节点数量。

## 接口

- `GET /api/callgraph/nodes?limit=300`
- `GET /api/callgraph/edges?limit=300`

不传 `limit` 时保持原有全量行为。

## 验证

- `go test ./internal/callgraph ./internal/server`
- `npm run build`（`web/`）
