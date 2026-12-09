<script setup lang="ts">
import { computed } from 'vue'
import { bytes } from '../services/types'
const props = defineProps<{ samples: { rx: number; tx: number }[] }>()
const maximum = computed(() => Math.max(1024, ...props.samples.flatMap(item => [item.rx, item.tx])))
const points = (key: 'rx' | 'tx') => {
  const padded = [...Array(Math.max(0, 60 - props.samples.length)).fill({ rx: 0, tx: 0 }), ...props.samples].slice(-60)
  return padded.map((sample, index) => `${index / 59 * 800},${155 - sample[key] / maximum.value * 138}`).join(' ')
}
</script>

<template>
  <div class="chart-wrap" role="img" aria-label="最近一分钟 TUN 收发速率曲线">
    <div class="chart-axis"><span>{{ bytes(maximum, true) }}</span><span>{{ bytes(maximum / 2, true) }}</span><span>0 B/s</span></div>
    <svg class="traffic-chart" viewBox="0 0 800 160" preserveAspectRatio="none">
      <defs><linearGradient id="fill-rx" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="#1a937d" stop-opacity=".16"/><stop offset="100%" stop-color="#1a937d" stop-opacity="0"/></linearGradient></defs>
      <path d="M0 17H800 M0 86H800 M0 155H800" class="chart-grid" />
      <polygon :points="`0,155 ${points('rx')} 800,155`" fill="url(#fill-rx)" />
      <polyline :points="points('rx')" fill="none" stroke="#1a937d" stroke-width="2.4" vector-effect="non-scaling-stroke" />
      <polyline :points="points('tx')" fill="none" stroke="#729fca" stroke-width="2" vector-effect="non-scaling-stroke" />
    </svg>
    <div class="chart-times"><span>60 秒前</span><span>30 秒前</span><span>现在</span></div>
  </div>
</template>
