/**
 * Vite 插件：构建时将 Vite 运行时 asset URL 构建函数改为基于 <base href> 动态计算。
 *
 * Vite 构建产物中硬编码了形如 `X=function(e){return"/"+e}` 的 asset URL 构建
 * 函数（变量名随 minified 变化：Vite 5 为 Rs，Vite 6 可能为 i 等），
 * 在非根 webroot 下动态创建的 <link rel="modulepreload"> 等资源无法获取正确的前缀。
 *
 * 此插件将该函数替换为运行时读取 <base href> 的版本：
 *   - 有 <base href="/app/"> 时返回 "/app/assets/..." （适配 webroot 部署）
 *   - 无 <base> 标签时返回 "/assets/..." （默认根路径）
 *
 * 同时保留 SPA 路由下的正确性：绝对路径不受页面 URL 影响，
 * 避免了纯相对路径在 /session/:id 等页面刷新时解析错误。
 *
 * 替代了原来服务器端的运行时重写（internal/server/static.go 中的
 * rewriteViteJSPaths / jsPathRewriter），消除了每次请求的解压/重压缩开销。
 */
// Matches Vite's asset URL builder: <minified_name>=function(e){return"/"+e}
// The variable name changes between Vite versions (Rs in v5, i in v6, etc.)
const ASSET_FN_RE = /(\w)=function\(e\)\{return"\/"\+e\}/;
const ASSET_FN_REPL = '$1=function(e){var b=document.querySelector(\'base[href]\');return((b?b.getAttribute(\'href\'):"/")+e).replace("//","/")}';

export default function relativePaths() {
  return {
    name: 'rewrite-vite-relative-paths',
    apply: 'build',

    generateBundle(_opts, bundle) {
      for (const [fileName, chunk] of Object.entries(bundle)) {
        if (chunk.type !== 'chunk' || !fileName.endsWith('.js')) continue;
        const src = chunk.code;
        const patched = src.replace(ASSET_FN_RE, ASSET_FN_REPL);
        if (patched !== src) {
          chunk.code = patched;
          console.log(`[rewrite-paths] patched asset URL builder in ${fileName}`);
        }
      }
    },
  };
}
