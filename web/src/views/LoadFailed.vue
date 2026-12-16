<template>
  <!-- 页面加载失败（模块页面包、懒加载页面下载失败）：说明可能的原因，给“刷新”按钮；
       “开发中”只用于模块确实没有这个页面（ModulePending） -->
  <div class="card" role="alert">
    <Empty icon="alert-triangle" :title="$t('loadfail.title')" :sub="$t('loadfail.sub')">
      <button type="button" class="btn pri" @click="reloadPage(path)"><Icon name="refresh" :size="14" />{{ $t('loadfail.refresh') }}</button>
    </Empty>
  </div>
</template>

<script setup>
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import { reloadPage } from '../loadfail'

// path：刷新后要打开的页面（为空时刷新当前页面）
defineProps({ path: { type: String, default: '' } })
</script>
