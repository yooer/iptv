<template>
  <router-view />
  <!-- 第一个页面（或页面框架）的脚本就下载失败：还没有任何页面显示，整页显示“页面加载失败” -->
  <div v-if="loadFail && !route.matched.length" class="zq-content"><LoadFailed :path="loadFail" /></div>
  <Toasts />
</template>

<script setup>
import { useRoute } from 'vue-router'
import Toasts from './components/Toasts.vue'
import LoadFailed from './views/LoadFailed.vue'
import { loadFail } from './loadfail'

const route = useRoute()
</script>
