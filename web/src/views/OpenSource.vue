<template>
  <!-- 开源许可（系统 › 开源许可）：固件里第三方软件的名称、版本、许可证、项目网址。清单在打固件时生成并放进固件
       （/usr/share/hotelos/licenses.json，接口 GET /api/system/opensource），不联网；打开时读一次，不轮询。
       上面一条说明 GPL / LGPL 软件的源码获取方式（每版发布的 GPL 源码包）。 -->
  <PageHeader :title="$t('oss.title')" :hint="$t('oss.hint')" />

  <Note kind="info" icon="info-circle" :title="$t('oss.offer_title')">
    {{ $t('oss.offer', { n: copyleft }) }}
  </Note>
  <Note v-if="data.missing && loaded" kind="warn" icon="alert-triangle">{{ $t('oss.missing') }}</Note>

  <ZqList :rows="rows" :loaded="loaded" row-key="key" store-key="opensource" :columns="columns" :filters="filters" :selectable="false"
    :title="$t('oss.list_title')" :sub="data.openwrt ? $t('oss.list_sub', { v: data.openwrt }) : ''" icon="file-text"
    :placeholder="$t('oss.search')" :empty-text="$t('oss.empty')" empty-icon="file-text" :export-name="$t('oss.title')" exportable>
    <template #cell-name="{ row }">
      <b>{{ row.name }}</b>
      <span v-if="row.use" class="sub2">{{ row.use }}</span>
      <span v-else-if="row.kind === 'openwrt' && row.packages.length > 1" class="sub2" :title="row.packages.join('\n')">{{ $t('oss.pkgs', { n: row.packages.length }) }}</span>
    </template>
    <template #cell-license="{ row }">
      <span class="mono">{{ row.license || '—' }}</span>
      <Chip v-if="row.copyleft" tone="info" class="oss-cl">{{ $t('oss.source_in_bundle') }}</Chip>
    </template>
    <template #cell-where="{ row }"><Chip :tone="row.module ? 'muted' : ''">{{ whereText(row) }}</Chip></template>
    <template #cell-url="{ row }">
      <a v-if="isHTTPURL(row.url)" :href="row.url" target="_blank" rel="noopener noreferrer" class="mono oss-url">{{ row.url }}</a>
      <span v-else class="faint">—</span>
    </template>
  </ZqList>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import Chip from '../components/Chip.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import ZqList from '../components/ZqList.vue'
import { get } from '../api'
import { t } from '../i18n'
import { toastError } from '../toast'
import { isHTTPURL } from '../validate'

const data = ref({ items: [], openwrt: '', missing: false })
const loaded = ref(false)
onMounted(async () => {
  try {
    data.value = await get('/system/opensource')
  } catch (e) {
    toastError(e)
  } finally {
    loaded.value = true
  }
})

// 每行加一个唯一键（同名源码包可能分属预装和模块）
const rows = computed(() => (data.value.items || []).map((x, i) => ({ ...x, key: i, packages: x.packages || [] })))
const copyleft = computed(() => rows.value.filter((x) => x.copyleft).length)

const MODULES = { router: 'oss.mod_router', iptv: 'oss.mod_iptv', auth: 'oss.mod_auth' }
const whereText = (row) => (row.module ? t('oss.with_module', { m: MODULES[row.module] ? t(MODULES[row.module]) : row.module }) : t('oss.builtin'))

const columns = computed(() => [
  { key: 'name', label: t('oss.name'), sortable: true },
  { key: 'version', label: t('oss.version'), class: 'mono', hide: 'sm' },
  { key: 'license', label: t('oss.license'), sortable: true, csv: (r) => r.license },
  { key: 'where', label: t('oss.where'), hide: 'sm', csv: (r) => whereText(r), sortBy: (r) => r.module },
  { key: 'url', label: t('oss.url'), hide: 'md', csv: (r) => r.url },
])
const filters = computed(() => [
  { value: 'all', label: t('oss.f_all') },
  { value: 'copyleft', label: t('oss.f_copyleft'), test: (r) => r.copyleft },
  { value: 'openwrt', label: t('oss.f_openwrt'), test: (r) => r.kind === 'openwrt' },
  { value: 'component', label: t('oss.f_component'), test: (r) => r.kind === 'component' },
])
</script>

<style scoped>
.oss-cl { margin-left: 6px; }
.oss-url { word-break: break-all; }
</style>
