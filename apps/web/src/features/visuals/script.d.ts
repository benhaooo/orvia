/** 由 vite.config.ts 的 bundledScript 插件提供：模块连同依赖打包成的一段独立脚本。 */
declare module "*?script" {
  const code: string;
  export default code;
}
