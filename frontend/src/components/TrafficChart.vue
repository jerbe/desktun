<script setup lang="ts">
import { computed } from 'vue'
import { bytes } from '../services/types'
const props = defineProps<{ samples: { rx: number; tx: number }[] }>()
const maximum = computed(() => Math.max(1024, ...props.samples.flatMap(item => [item.rx, item.tx])))
const points = (key: 'rx' | 'tx') => {
  const padded = [...Array(Math.max(0, 60 - props.samples.length)).fill({ rx: 0, tx: 0 }), ...props.samples].slice(-60)
  return padded.map((sample, index) => `${(index / 59 * 800).toFixed(1)},${(94 - sample[key] / maximum.value * 82).toFixed(1)}`).join(' ')
}
</script>

<template>
  <div class="chart-wrap" role="img" aria-label="60s TUN 速率">
    <div class="chart-header">
      <span class="chart-title">实时吞吐 · 60s</span>
      <div class="chart-meta">
        <span class="chart-legend"><i class="legend-rx"/>RX</span>
        <span class="chart-legend"><i class="legend-tx"/>TX</span>
        <span class="chart-peak mono">{{ bytes(maximum, true) }}</span>
      </div>
    </div>
    <div class="chart-canvas">
      <svg class="traffic-chart" viewBox="0 0 800 100" preserveAspectRatio="none">
        <defs>
          <linearGradient id="fill-rx" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--rx-color)" stop-opacity=".22"/>
            <stop offset="100%" stop-color="var(--rx-color)" stop-opacity="0"/>
          </linearGradient>
          <linearGradient id="fill-tx" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--tx-color)" stop-opacity=".14"/>
            <stop offset="100%" stop-color="var(--tx-color)" stop-opacity="0"/>
          </linearGradient>
        </defs>
        <path d="M0 12H800 M0 53H800 M0 94H800" class="chart-grid" />
        <polygon :points="`0,94 ${points('tx')} 800,94`" fill="url(#fill-tx)" />
        <polygon :points="`0,94 ${points('rx')} 800,94`" fill="url(#fill-rx)" />
        <polyline :points="points('tx')" fill="none" stroke="var(--tx-color)" stroke-width="1.6" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
        <polyline :points="points('rx')" fill="none" stroke="var(--rx-color)" stroke-width="2" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
      </svg>
    </div>
  </div>
</template>
