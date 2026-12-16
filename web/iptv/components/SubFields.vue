<template>
  <!-- 组播上联一个子接口的设置：VLAN、MAC（可选）、获取地址方式、静态地址或 DHCP 认证参数、IGMP 版本、静态路由（添加上联和修改子接口共用） -->
  <div class="form">
    <div class="row2">
      <div class="fld">
        <label class="req" :for="pre + 'vid'">{{ needVlan ? mt('up.vlan_range_shared') : mt('up.vlan_range') }}</label>
        <input :id="pre + 'vid'" v-model.number="s.vid" type="number" :min="needVlan ? 1 : 0" max="4094" class="inp num" :required="needVlan" />
        <div class="hint">{{ needVlan ? mt('up.vid_hint_shared') : mt('up.vid_hint') }}</div>
      </div>
      <div class="fld">
        <label>{{ mt('up.proto') }}</label>
        <Seg v-model="s.proto" :options="[{ value: 'dhcp', label: 'DHCP' }, { value: 'static', label: mt('up.proto_static_short') }]" />
      </div>
    </div>
    <div class="fld">
      <label :for="pre + 'mac'">{{ mt('up.mac') }}</label>
      <MacInput :id="pre + 'mac'" v-model="s.mac" />
      <div v-if="macErr" class="err-msg">{{ mt('errors.bad_mac') }}</div>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('up.mac_hint') }}</span></div>
    </div>
    <template v-if="s.proto === 'static'">
      <div class="row2">
        <div class="fld"><label class="req">{{ mt('up.ip') }}</label><IpInput v-model="s.ip" kind="host" required placeholder="10.85.0.2" /></div>
        <div class="fld"><label class="req">{{ mt('up.mask') }}</label><IpInput v-model="s.mask" kind="mask" :min="8" :max="32" required /></div>
      </div>
      <div class="fld"><label>{{ mt('up.gateway') }}</label><IpInput v-model="s.gateway" kind="host" /></div>
    </template>
    <template v-else>
      <div class="fld">
        <label :for="pre + 'vendor'">{{ mt('up.vendor') }}</label>
        <input :id="pre + 'vendor'" v-model.trim="s.vendor" class="inp" maxlength="64" />
      </div>
      <div class="row2">
        <div class="fld">
          <label :for="pre + 'cid'">{{ mt('up.client_id') }}</label>
          <input :id="pre + 'cid'" v-model.trim="s.client_id" class="inp mono" :placeholder="mt('up.hex')" />
        </div>
        <div class="fld">
          <label :for="pre + 'o125'">{{ mt('up.opt125') }}</label>
          <input :id="pre + 'o125'" v-model.trim="s.opt125" class="inp mono" :placeholder="mt('up.hex')" />
        </div>
      </div>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('up.auth_hint') }}</span></div>
    </template>
    <div class="fld">
      <label>{{ mt('up.igmp') }}</label>
      <Seg v-model="s.igmp" :options="['auto', '2', '3'].map((v) => ({ value: v, label: mt('up.igmp_' + v) }))" />
    </div>
    <div class="fld">
      <label :for="pre + 'routes'">{{ mt('up.routes') }}</label>
      <textarea :id="pre + 'routes'" v-model="s.routesText" class="inp mono" rows="2" placeholder="10.10.0.0 255.255.0.0" />
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('up.routes_hint') }}</span></div>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { Icon, IpInput, MacInput, Seg, isMAC, moduleT } from '@zq/sdk'
import { macBad } from '../common.js'

// needVlan：和路由系统共用的网口，只能建带 VLAN 的接口（VLAN 1–4094）
const props = defineProps({ s: Object, pre: { type: String, default: 'sub-' }, needVlan: Boolean })
const mt = moduleT('iptv')
// 格式对但不能用的 MAC（组播、全 0）：MacInput 只查格式，这里补一句
const macErr = computed(() => !!props.s.mac && isMAC(props.s.mac) && macBad(props.s.mac))
</script>
