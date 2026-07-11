# D3 Vendor Global Fix

## 背景

调用图页面通过 `loadD3()` 加载 `vendor/d3.min.js`，并期望脚本执行后暴露 `window.d3`。直接复制 d3 的 UMD 构建时，若运行环境中存在 CommonJS 风格的 `exports/module` 全局，UMD 会写入 `exports` 而不是 `window.d3`，导致运行时报错：

```text
d3 vendor script did not expose window.d3
```

## 修复

- 新增 `web/scripts/d3-vendor-entry.mjs`。
- `copy-vendor.mjs` 改为通过 esbuild 打包该入口。
- 入口脚本明确执行 `globalThis.d3 = d3`，确保浏览器运行时总能通过 `window.d3` 访问 d3。

## 验证

- `npm run vendor:force`
- `npm run build`
- 使用 Node VM 模拟存在 `exports/module` 的环境，确认 `dist/vendor/d3.min.js` 仍暴露 `d3`。
