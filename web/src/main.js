import { createApp } from 'vue'
// 自有样式：设计变量、基础、控件、页面骨架、浮层、框架
import './styles/index.css'
import App from './App.vue'
import router from './router'
import { i18n } from './i18n'
import { initTheme } from './theme'

initTheme()
createApp(App).use(i18n).use(router).mount('#app')
