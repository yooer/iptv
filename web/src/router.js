import { createRouter, createWebHashHistory } from 'vue-router'
import { get } from './api'
import { session, setSession } from './session'
import { i18n, setLang } from './i18n'
import iptvModule from '../iptv/index.js'

// Merge IPTV module i18n messages under m.iptv.*
for (const [lang, msgs] of Object.entries(iptvModule.messages || {})) {
  const cur = i18n.global.getLocaleMessage(lang) || {}
  i18n.global.setLocaleMessage(lang, {
    ...cur,
    m: { ...(cur.m || {}), iptv: msgs },
  })
}

const pageRoutes = Object.entries(iptvModule.pages).map(([name, comp]) => ({
  path: name,
  component: comp,
}))

const routes = [
  { path: '/setup', component: () => import('./views/Setup.vue'), meta: { public: true } },
  { path: '/login', component: () => import('./views/Login.vue'), meta: { public: true } },
  {
    path: '/',
    component: () => import('./layouts/StandaloneLayout.vue'),
    children: [
      { path: '', redirect: '/status' },
      ...pageRoutes,
      {
        path: 'm/iptv/:page',
        redirect: (to) => `/${to.params.page}`,
      },
      { path: ':pathMatch(.*)*', redirect: '/status' },
    ],
  },
]

const router = createRouter({ history: createWebHashHistory(), routes })

export async function loadState() {
  const st = await get('/auth/state')
  session.initialized = !!st.initialized
  session.setupAllowed = !!st.setup_allowed
  session.lang = 'zh-CN'
  session.languages = ['zh-CN']
  setLang('zh-CN')
  setSession(st.session)
  session.loaded = true
}

router.beforeEach(async (to) => {
  if (!session.loaded) {
    try {
      await loadState()
    } catch {
      session.loaded = false
    }
  }
  if (!session.initialized) return to.path === '/setup' ? true : '/setup'
  if (to.path === '/setup') return session.user ? '/status' : '/login'
  if (to.meta.public) return session.user ? '/status' : true
  if (!session.user) {
    return { path: '/login', query: to.fullPath !== '/status' ? { redirect: to.fullPath } : {} }
  }
  return true
})

export default router
