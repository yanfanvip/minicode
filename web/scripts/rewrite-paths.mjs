/**
 * Vite 插件：构建时将 Vite 运行时 Rs() 函数改为基于 <base href> 动态计算。
 *
 * Vite 构建产物中 Rs() 函数硬编码了 `return "/"+e`，在非根 webroot 下
 * 动态创建的 <link rel="modulepreload"> 无法获取正确的前缀。
 *
 * 此插件将 Rs() 替换为运行时读取 <base href> 的版本：
 *   - 有 <base href="/app/"> 时返回 "/app/assets/..." （适配 webroot 部署）
 *   - 无 <base> 标签时返回 "/assets/..." （默认根路径）
 *
 * 同时保留 SPA 路由下的正确性：绝对路径不受页面 URL 影响，
 * 避免了纯相对路径在 /session/:id 等页面刷新时解析错误。
 *
 * 替代了原来服务器端的运行时重写（internal/server/static.go 中的
 * rewriteViteJSPaths / jsPathRewriter），消除了每次请求的解压/重压缩开销。
 */
export default function relativePaths() {
  return {
    name: 'rewrite-vite-relative-paths',
    apply: 'build',

    generateBundle(_opts, bundle) {
      for (const [fileName, chunk] of Object.entries(bundle)) {
        if (chunk.type !== 'chunk' || !fileName.endsWith('.js')) continue;
        // Vite emits: const Rs=function(e){return"/"+e}
        // Rewrite to: const Rs=function(e){var b=document.querySelector('base[href]');return((b?b.getAttribute('href'):"/")+e).replace("//","/")}
        const src = chunk.code;
        const patched = src.replace(
          'Rs=function(e){return"/"+e}',
          'Rs=function(e){var b=document.querySelector(\'base[href]\');return((b?b.getAttribute(\'href\'):"/")+e).replace("//","/")}',        );
        if (patched !== src) {
          chunk.code = patched;
        }
      }
    },
  };
}
