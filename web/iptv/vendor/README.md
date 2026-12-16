# 第三方前端库

| 文件 | 来源 | 版本 | 许可 | 用途 |
|---|---|---|---|---|
| `mpegts.mjs` | npm `mpegts.js` 包的 `dist/mpegts.js`，外面包一层成 ES 模块 | 1.8.2 | Apache-2.0（见 `mpegts.js-LICENSE`） | 频道预览、试播：在网页里直接播 HTTP-TS 流（MSE），起播快 |
| `hls.light.mjs` | npm `hls.js` 包的 `dist/hls.light.mjs` | 1.5.20 | Apache-2.0（见 `hls.js-LICENSE`） | 频道预览、试播在不支持 MSE 的浏览器（如老版本 iOS Safari）里退回 HLS |

打包进 IPTV 模块的页面文件，不改共用的 `web/package.json`。开源许可声明需要登记 hls.js、mpegts.js（都是 Apache-2.0）。
