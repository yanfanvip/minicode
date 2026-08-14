/**
 * Vite 插件：构建时将 Vite 运行时 Rs() 函数的绝对路径改为相对路径。
 *
 * Vite 构建产物中 Rs() 函数硬编码了 `return "/"+e`，导致资源路径在
 * 非根 webroot（如 /app/minicode）下加载失败。此插件在构建输出阶段
 * 将其改为 `return e`，使路径相对于当前模块 URL，配合 <base href> 正确解析。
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
        // Rewrite to: const Rs=function(e){return e}
        const src = chunk.code;
        const patched = src.replace(
          'Rs=function(e){return"/"+e}',
          'Rs=function(e){return e}',
        );
        if (patched !== src) {
          chunk.code = patched;
        }
      }
    },
  };
}
