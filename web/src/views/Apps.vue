<template>
  <!-- 全部应用（应用 › 全部应用，基座 1.0.6）：已装模块的入口卡片，点卡片进模块的第一个页面；
       自己有一级菜单的模块也列在这里。管理员在最后看到“安装更多”（模块管理） -->
  <PageHeader :title="$t('menu.apps')" :hint="$t('apps.hint')" />
  <div class="lk-grid">
    <router-link v-for="a in apps" :key="a.name" :to="a.to" class="card lk-card">
      <span class="lk-ic"><Icon :name="a.icon" :size="18" /></span>
      <div class="lk-tx">
        <b>{{ a.title }}</b>
        <span class="lk-sum">{{ a.desc || $t('apps.pages', { n: a.pages }) }}</span>
        <span class="lk-st faint">{{ $t('apps.where', { v: a.where }) }}</span>
      </div>
      <Icon name="chevron-right" :size="16" class="lk-go" />
    </router-link>
    <router-link v-if="canManage" to="/system/modules" class="card lk-card">
      <span class="lk-ic"><Icon name="package" :size="18" /></span>
      <div class="lk-tx">
        <b>{{ $t('apps.more') }}</b>
        <span class="lk-sum">{{ $t('apps.more_sub') }}</span>
      </div>
      <Icon name="chevron-right" :size="16" class="lk-go" />
    </router-link>
  </div>
  <Empty v-if="!apps.length && !canManage" icon="apps" :title="$t('apps.empty')" />
</template>

<script setup>
import { computed } from 'vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import { buildMenu } from '../menu'
import { tm } from '../i18n'
import { session } from '../session'

const canManage = computed(() => ['admin', 'engineer'].includes(session.user?.role))

// 每个模块：在菜单里出现的第一个页面、页面数、所在的一级菜单（按菜单显示顺序，所以和左侧一致、已按角色过滤）
const apps = computed(() => {
  const menu = buildMenu(session.modules)
  const byName = new Map()
  for (const n of menu) {
    for (const s of n.sections) {
      for (const it of s.items) {
        if (!it.module) continue
        let a = byName.get(it.module)
        if (!a) {
          const m = session.modules.find((x) => x.name === it.module)
          const first = (m.menu || []).find((x) => x.group_icon)
          a = { name: m.name, title: tm(m, m.title), desc: m.description ? tm(m, m.description) : '', icon: first?.group_icon || it.icon || 'package', to: it.path, pages: 0, wheres: [] }
          byName.set(it.module, a)
        }
        a.pages++
        if (!a.wheres.includes(n.title)) a.wheres.push(n.title)
      }
    }
  }
  return [...byName.values()].map((a) => ({ ...a, where: a.wheres.join('、') }))
})
</script>
