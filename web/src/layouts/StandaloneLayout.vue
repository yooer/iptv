<template>
  <div class="zq-shell">
    <aside class="zq-rail" aria-label="IPTV Navigation">
      <div class="zq-brand" title="IPTV Server">
        <span class="zq-brand-mark">TV</span>
      </div>
      <nav class="zq-nav">
        <router-link
          v-for="item in navItems"
          :key="item.to"
          :to="item.to"
          class="zq-nav-item"
          :class="{ active: route.path === item.to || route.path === '/m/iptv' + item.to }"
        >
          <span class="zq-nav-label">{{ item.label }}</span>
        </router-link>
      </nav>
      <div class="zq-rail-foot">
        <button class="zq-rail-btn" type="button" @click="toggleLang" :title="currentLang === 'zh-CN' ? 'Switch to English' : '切换到中文'">
          {{ currentLang === 'zh-CN' ? 'EN' : '中' }}
        </button>
        <button class="zq-rail-btn" type="button" @click="toggleTheme" :title="dark ? 'Light mode' : 'Dark mode'">
          {{ dark ? '☀' : '☾' }}
        </button>
      </div>
    </aside>

    <main class="zq-main">
      <div class="zq-content">
        <router-view />
      </div>
    </main>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { locale, setLang } from '../i18n'
import { dark, toggleTheme } from '../theme'

const route = useRoute()
const currentLang = computed(() => locale())

const navItems = computed(() => {
  const isEn = currentLang.value === 'en'
  return [
    { to: '/status', label: isEn ? 'Status' : '运行状态' },
    { to: '/channels', label: isEn ? 'Channels' : '频道管理' },
    { to: '/uplinks', label: isEn ? 'Uplinks' : '上联线路' },
    { to: '/epg', label: isEn ? 'EPG' : '节目单' },
    { to: '/replay', label: isEn ? 'Replay' : '回放录制' },
    { to: '/settings', label: isEn ? 'Settings' : '服务设置' },
  ]
})

function toggleLang() {
  const next = currentLang.value === 'zh-CN' ? 'en' : 'zh-CN'
  setLang(next)
  localStorage.setItem('iptv_lang', next)
}
</script>

<style scoped>
.zq-shell {
  display: flex;
  min-height: 100vh;
  background: var(--bg, #f5f6f8);
  color: var(--fg, #111827);
}
.zq-rail {
  width: 148px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  padding: 16px 10px;
  background: var(--card, #ffffff);
  border-right: 1px solid var(--border, #e5e7eb);
  gap: 16px;
}
.zq-brand {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 40px;
}
.zq-brand-mark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 10px;
  background: var(--accent, #2563eb);
  color: #fff;
  font-weight: 700;
  font-size: 14px;
  letter-spacing: 0.5px;
}
.zq-nav {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
}
.zq-nav-item {
  display: flex;
  align-items: center;
  padding: 9px 12px;
  border-radius: 8px;
  color: var(--fg-muted, #4b5563);
  text-decoration: none;
  font-size: 14px;
  font-weight: 500;
  transition: background 0.15s, color 0.15s;
}
.zq-nav-item:hover {
  background: var(--hover, rgba(0, 0, 0, 0.04));
  color: var(--fg, #111827);
}
.zq-nav-item.active {
  background: var(--accent-soft, rgba(37, 99, 235, 0.1));
  color: var(--accent, #2563eb);
  font-weight: 600;
}
.zq-rail-foot {
  display: flex;
  gap: 8px;
  justify-content: center;
  padding-top: 8px;
  border-top: 1px solid var(--border, #e5e7eb);
}
.zq-rail-btn {
  flex: 1;
  height: 32px;
  border-radius: 6px;
  border: 1px solid var(--border, #e5e7eb);
  background: transparent;
  color: var(--fg, #111827);
  cursor: pointer;
  font-size: 12px;
  font-weight: 600;
}
.zq-rail-btn:hover {
  background: var(--hover, rgba(0, 0, 0, 0.04));
}
.zq-main {
  flex: 1;
  min-width: 0;
  overflow-x: hidden;
}
.zq-content {
  max-width: 1400px;
  margin: 0 auto;
  padding: 20px 24px 40px;
}
@media (max-width: 768px) {
  .zq-shell {
    flex-direction: column;
  }
  .zq-rail {
    width: 100%;
    flex-direction: row;
    align-items: center;
    padding: 8px 12px;
    border-right: none;
    border-bottom: 1px solid var(--border, #e5e7eb);
    overflow-x: auto;
  }
  .zq-nav {
    flex-direction: row;
  }
  .zq-rail-foot {
    border-top: none;
    padding-top: 0;
  }
}
</style>
