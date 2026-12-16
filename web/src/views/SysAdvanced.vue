<template>
  <!-- 高级设置：性能（流量卸载、CPU 中断均衡、多核分流、网卡调优四项、限制 CPU 深度休眠）、启动参数（关闭漏洞缓解，重启生效）、ALG、内核参数（名称下面小字写内核参数名；说明行写范围、出厂值和系统当前生效的值，
       连接跟踪上限旁显示实时用量）；最后一行恢复出厂值 -->
  <PageHeader :title="$t('menu.advanced')" :hint="$t('sys.advanced_hint2')" />
  <Card :title="$t('sys.perf')" icon="tune" collapsible collapse-key="sys.adv.perf" flush>
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ $t('sys.offload2') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.offload_hint2') }}</span></div></div>
        <div class="ctl"><Switch v-model="f.offload" :label="$t('sys.offload2')" /></div>
      </div>
      <div class="srow" :class="{ dis: !d.irq_available }">
        <div class="sl"><b>{{ $t('sys.irqbalance2') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.irqbalance_hint2', { n: d.cores || 1 }) }}</span></div></div>
        <div class="ctl"><Switch v-model="f.irqbalance" :disabled="!d.irq_available" :label="$t('sys.irqbalance2')" /></div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('sys.packet_steering2') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.packet_steering_hint2') }}</span></div></div>
        <div class="ctl"><Switch v-model="f.packet_steering" :label="$t('sys.packet_steering2')" /></div>
      </div>
      <!-- 网卡调优（第二批）：网卡不支持的项由系统自动跳过 -->
      <div v-for="k in NIC" :key="k" class="srow" :class="{ dis: k === 'limit_cstate' && !d.cstate_available }">
        <div class="sl"><b>{{ $t('sys.' + k) }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.' + k + '_hint') }}</span></div>
          <!-- 外网口流控改了下次开机才生效（调流控有的网卡会重新连接） -->
          <div v-if="k === 'wan_pause_off' && f.wan_pause_off !== saved.pause" class="help warn-t"><Icon name="alert-triangle" :size="13" /><span>{{ $t('sys.wan_pause_reboot') }}</span></div>
          <div v-if="k === 'limit_cstate' && loaded && !d.cstate_available" class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.cstate_unavailable') }}</span></div>
        </div>
        <div class="ctl"><Switch v-model="f[k]" :disabled="k === 'limit_cstate' && !d.cstate_available" :label="$t('sys.' + k)" /></div>
      </div>
    </div>
  </Card>

  <!-- 启动参数：写 GRUB 环境（两个系统共用），重启后生效；旧版固件安装的设备不可用；“当前”是本次开机实际生效的值，和保存的不同时标橙 -->
  <Card :title="$t('sys.boot_params')" icon="cpu" :sub="$t('sys.boot_params_sub')" collapsible collapse-key="sys.adv.boot" flush>
    <div class="srows">
      <div v-if="loaded && !d.boot_available" class="srow"><Note kind="warn" class="grow">{{ $t('sys.boot_unavailable') }}</Note></div>
      <div v-else-if="rebootNeeded" class="srow"><Note kind="warn" class="grow">{{ $t('sys.reboot_needed') }}</Note></div>
      <div v-for="k in BOOT" :key="k" class="srow" :class="{ dis: !d.boot_available }">
        <div class="sl"><b>{{ $t('sys.' + k) }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.' + k + '_hint') }}
            <template v-if="d.boot_available"> · <span :class="{ 'warn-t': d.boot_current[k] !== saved.boot[k] }">{{ $t('sys.boot_cur', { v: d.boot_current[k] ? $t('sys.on') : $t('sys.off') }) }}</span></template></span></div>
          <div v-if="k === 'mitigations_off' && f.mitigations_off" class="help warn-t"><Icon name="alert-triangle" :size="13" /><span>{{ $t('sys.mitigations_risk') }}</span></div>
        </div>
        <div class="ctl"><Switch v-model="f[k]" :disabled="!d.boot_available" :label="$t('sys.' + k)" /></div>
      </div>
    </div>
  </Card>

  <Card title="ALG" icon="tune" :sub="$t('sys.alg_sub')" collapsible collapse-key="sys.adv.alg" flush>
    <div class="srows">
      <div v-if="loaded && !d.alg_available" class="srow"><Note kind="warn" class="grow">{{ $t('sys.alg_unavailable') }}</Note></div>
      <div v-for="k in ALGS" :key="k" class="srow">
        <div class="sl"><b>{{ $t('sys.alg_' + k) }}</b><div v-if="k === 'sip'" class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.alg_sip_hint') }}</span></div></div>
        <div class="ctl"><Switch v-model="f.alg[k]" :label="$t('sys.alg_' + k)" /></div>
      </div>
    </div>
  </Card>

  <Card :title="$t('sys.kernel_params')" icon="tune" collapsible collapse-key="sys.adv.kernel" flush>
    <div class="srows">
      <div v-for="p in d.params" :key="p.key" class="srow">
        <div class="sl">
          <label :for="'ka-' + p.key">{{ $t('sys.k2_' + p.key) }}</label>
          <div class="sa-sysctl mono">{{ p.sysctl }}</div>
          <!-- 连接跟踪上限：实时用量（顶栏每 5 秒的状态里就有）；其他参数：范围、出厂值、当前生效值（和保存的值不同时标橙） -->
          <div v-if="p.sysctl === 'net.netfilter.nf_conntrack_max' && live.status.conns_max" class="help"><Icon name="info-circle" :size="13" />
            <span>{{ $t('sys.ct_now', { a: num(live.status.conns || 0), b: num(live.status.conns_max) }) }} · {{ $t('sys.k_def', { def: show(p, p.default) }) }}</span></div>
          <div v-else class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.k_meta2', { range: p.bool ? $t('sys.on_off') : `${p.min}–${p.max}`, def: show(p, p.default) }) }}
            <template v-if="d.current[p.key] != null"> · <span :class="{ 'warn-t': d.current[p.key] !== saved[p.key] }">{{ $t('sys.k_cur', { v: show(p, d.current[p.key]) }) }}</span></template></span></div>
          <div v-if="!p.bool && bad(p)" class="err-t">{{ $t('sys.k_bad', { min: p.min, max: p.max }) }}</div>
        </div>
        <div class="ctl">
          <Switch v-if="p.bool" :id="'ka-' + p.key" :model-value="f.kernel[p.key] === 1" :label="$t('sys.k2_' + p.key)" @update:model-value="(v) => (f.kernel[p.key] = v ? 1 : 0)" />
          <label v-else-if="SEC.includes(p.key)" class="unit-inp" :class="{ err: bad(p) }"><input :id="'ka-' + p.key" v-model.number="f.kernel[p.key]" type="number" :min="p.min" :max="p.max" class="num" :aria-invalid="bad(p)" /><em>{{ $t('sys.sec') }}</em></label>
          <input v-else :id="'ka-' + p.key" v-model.number="f.kernel[p.key]" type="number" :min="p.min" :max="p.max" class="inp num sa-num" :class="{ err: bad(p) }" :aria-invalid="bad(p)" />
        </div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('sys.factory_vals') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.factory_vals_hint') }}</span></div></div>
        <div class="ctl"><button type="button" class="btn" @click="restoreDefaults">{{ $t('sys.factory_vals') }}</button></div>
      </div>
    </div>
  </Card>
  <Note v-if="error" kind="bad" class="sa-err">{{ error }}</Note>
  <SaveBar :dirty="dirty" @reset="reset">
    <template #save>
      <ConfirmButton btn-class="btn pri" :danger="false" :disabled="!dirty || anyBad" :message="$t('sys.advanced_confirm')" :action="save">{{ $t('common.save') }}</ConfirmButton>
    </template>
  </SaveBar>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { get, put } from '../api'
import { errText, t } from '../i18n'
import { toast } from '../toast'
import Card from '../components/Card.vue'
import Icon from '../components/Icon.vue'
import { live } from '../live'
import { num } from '../format'
import ConfirmButton from '../components/ConfirmButton.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import SaveBar from '../components/SaveBar.vue'
import Switch from '../components/Switch.vue'
import { useDirty } from '../dirty'

const ALGS = ['ftp', 'sip', 'pptp', 'tftp', 'h323']
// 网卡调优四项（出厂开）、限制 CPU 深度休眠（出厂关，立即生效）；启动参数（出厂关，重启生效）
const NIC = ['udp_gro_fwd', 'adaptive_coalesce', 'irq_affinity', 'wan_pause_off', 'limit_cstate']
const BOOT = ['mitigations_off']
// 以秒为单位的参数（输入框后面写“秒”）
const SEC = ['tcp_established', 'udp_timeout', 'udp_stream', 'tcp_fin_timeout']
const d = reactive({ params: [], current: {}, irq_available: true, alg_available: true, cores: 1, boot_available: false, boot_current: {}, cstate_available: true })
// 上次保存（接口返回）的内核参数和启动参数，和系统当前生效的值比较
const saved = ref({ boot: {}, pause: true })
const f = reactive({ alg: {}, irqbalance: false, packet_steering: false, offload: true, udp_gro_fwd: true, adaptive_coalesce: true, irq_affinity: true, wan_pause_off: true,
  limit_cstate: false, mitigations_off: false, kernel: {} })
const { dirty, mark, reset } = useDirty(() => f)
const error = ref('')
const loaded = ref(false)

async function load() {
  try {
    const x = await get('/system/advanced')
    Object.assign(d, x)
    d.current = x.current || {}
    d.boot_current = x.boot_current || {}
    saved.value = { ...x.kernel, boot: { mitigations_off: !!x.mitigations_off }, pause: !!x.wan_pause_off }
    Object.assign(f, { alg: { ...x.alg }, irqbalance: x.irqbalance, packet_steering: x.packet_steering, offload: x.offload, kernel: { ...x.kernel } })
    for (const k of [...NIC, ...BOOT]) f[k] = !!x[k]
    mark()
    loaded.value = true
  } catch (e) { error.value = errText(e) }
}
onMounted(load)

// 开关类参数显示“开 / 关”，其余显示数字
const show = (p, v) => (v == null ? '-' : p.bool ? (v ? t('sys.on') : t('sys.off')) : v)
const bad = (p) => { const v = f.kernel[p.key]; return !(Number.isInteger(v) && v >= p.min && v <= p.max) }
const anyBad = computed(() => d.params.some(bad))
// 保存的启动参数和本次开机生效的不同：要重启
const rebootNeeded = computed(() => d.boot_available && BOOT.some((k) => !!d.boot_current[k] !== !!saved.value.boot[k]))
function restoreDefaults() {
  for (const p of d.params) f.kernel[p.key] = p.default
}
async function save() {
  if (anyBad.value) return
  error.value = ''
  try {
    await put('/system/advanced', f)
    mark()
    toast(t('common.saved'))
    load()
  } catch (e) { error.value = errText(e) }
}
</script>

<style scoped>
.sa-err { margin-top: var(--sp-4); }
.sa-num { width: 120px; text-align: right; }
.sa-sysctl { font-size: var(--fs-12); color: var(--text-3); overflow-wrap: anywhere; }
</style>
