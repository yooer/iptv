<template>
  <PageHeader title="优选节点" sub="每 30 分钟自动并发测速，为在线台标与资源下载选定延迟最低的 Cloudflare 节点" />

  <Card title="Cloudflare 优选状态" icon="world" flush>
    <div class="srows">
      <div class="srow">
        <div class="sl">
          <b>当前节点 IP</b>
          <div class="help">目标镜像：gh.tool.do / raw.gh.tool.do</div>
        </div>
        <div class="ctl">
          <StatusDot v-if="cf.ip" level="ok"><span class="mono">{{ cf.ip }}</span></StatusDot>
          <StatusDot v-else level="off">未检测到可用节点（使用默认 DNS）</StatusDot>
        </div>
      </div>

      <div class="srow">
        <div class="sl">
          <b>测速延迟</b>
          <div class="help">HTTPS 握手与响应耗时</div>
        </div>
        <div class="ctl">
          <span class="mono">{{ cf.ip ? cf.rtt_ms + ' ms' : '-' }}</span>
        </div>
      </div>

      <div class="srow">
        <div class="sl">
          <b>最近优选时间</b>
          <div class="help">系统启动时立即优选一次，之后每 30 分钟自动刷新</div>
        </div>
        <div class="ctl">
          <span>{{ cf.updated_at ? datetime(cf.updated_at) : '尚未测速' }}</span>
        </div>
      </div>
    </div>
    <template #actions>
      <button type="button" class="btn pri sm" :disabled="busy" @click="refresh">
        {{ busy ? '测速优选...' : '立即测速优选' }}
      </button>
    </template>
  </Card>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { Card, PageHeader, StatusDot, datetime, moduleApi, toast, toastError } from '@zq/sdk'

const api = moduleApi('iptv')
const cf = ref({})
const busy = ref(false)

async function load() {
  try {
    const r = await api.get('/logos')
    cf.value = r.cf || {}
  } catch (e) {
    toastError(e)
  }
}

async function refresh() {
  busy.value = true
  try {
    cf.value = await api.post('/logos/cf/refresh')
    toast(cf.value?.ip ? `已选定 ${cf.value.ip}（${cf.value.rtt_ms} ms）` : '未检测到可用 CF 节点')
  } catch (e) {
    toastError(e)
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
