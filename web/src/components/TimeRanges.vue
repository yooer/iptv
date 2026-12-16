<template>
  <!-- 生效周期：勾选星期 + 一段或多段起止时间。v-model：{ days: [1..7], ranges: [{ start: '08:00', end: '18:00' }] } -->
  <div class="zq-time-ranges">
    <div class="picks">
      <button v-for="d in 7" :key="d" type="button" :class="{ on: value.days.includes(d) }" :aria-pressed="value.days.includes(d)" @click="toggleDay(d)">{{ $t('time.day' + d) }}</button>
      <button type="button" class="tr-all" @click="all">{{ $t('time.every_day') }}</button>
    </div>
    <div v-for="(r, i) in value.ranges" :key="i" class="tr-row">
      <input type="time" class="inp num" :value="r.start" :aria-label="$t('time.start')" @input="(e) => setRange(i, 'start', e.target.value)" />
      <span class="faint">—</span>
      <input type="time" class="inp num" :value="r.end" :aria-label="$t('time.end')" @input="(e) => setRange(i, 'end', e.target.value)" />
      <button v-if="value.ranges.length > 1" type="button" class="icon-btn sm" :aria-label="$t('common.delete')" @click="remove(i)"><Icon name="x" :size="16" /></button>
    </div>
    <button v-if="value.ranges.length < max" type="button" class="btn link" @click="add"><Icon name="plus" :size="15" />{{ $t('time.add_range') }}</button>
    <div v-if="!value.days.length" class="err-msg">{{ $t('time.no_day') }}</div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import Icon from './Icon.vue'

const props = defineProps({ modelValue: Object, max: { type: Number, default: 4 } })
const emit = defineEmits(['update:modelValue'])
const value = computed(() => ({ days: props.modelValue?.days || [], ranges: props.modelValue?.ranges?.length ? props.modelValue.ranges : [{ start: '00:00', end: '23:59' }] }))
const update = (v) => emit('update:modelValue', { ...value.value, ...v })
const toggleDay = (d) => update({ days: value.value.days.includes(d) ? value.value.days.filter((x) => x !== d) : [...value.value.days, d].sort() })
const all = () => update({ days: [1, 2, 3, 4, 5, 6, 7] })
const setRange = (i, k, v) => update({ ranges: value.value.ranges.map((r, j) => (j === i ? { ...r, [k]: v } : r)) })
const add = () => update({ ranges: [...value.value.ranges, { start: '00:00', end: '23:59' }] })
const remove = (i) => update({ ranges: value.value.ranges.filter((_, j) => j !== i) })
</script>

<style scoped>
.zq-time-ranges { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; }
.picks .tr-all { border-style: dashed; }
.tr-row { display: flex; align-items: center; gap: 8px; }
.tr-row .inp { width: 120px; }
</style>
