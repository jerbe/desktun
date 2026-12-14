<script setup lang="ts">
defineProps<{ name: string; size?: number }>()
const paths: Record<string, string> = {
  grid: 'M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z',
  server: 'M4 3h16v7H4z M4 14h16v7H4z M7 6.5h.01 M7 17.5h.01 M14 6.5h3 M14 17.5h3',
  network: 'M9 3h6v6H9z M3 15h6v6H3z M15 15h6v6h-6z M12 9v3 M6 15v-3h12v3',
  logs: 'M8 3h12v18H4V7z M8 3v5H4 M8 12h8 M8 16h8',
  settings: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8 M10 2h4l.6 3 2 .9 2.8-1 2 3.4-2.2 2v2.4l2.2 2-2 3.4-2.8-1-2 .9-.6 3h-4l-.6-3-2-.9-2.8 1-2-3.4 2.2-2v-2.4l-2.2-2 2-3.4 2.8 1 2-.9z',
  power: 'M12 3v9 M6.3 6.3a8.5 8.5 0 1 0 11.4 0',
  stop: 'M7 7h10v10H7z',
  plus: 'M12 5v14 M5 12h14',
  down: 'M12 4v15 M6 13l6 6 6-6',
  up: 'M12 20V5 M6 11l6-6 6 6',
  check: 'M5 12.5l4.2 4.2L19 7',
  minus: 'M5 12h14',
  close: 'M6 6l12 12 M18 6L6 18',
  edit: 'M15 4l5 5 M4 20l5-1L21 7l-5-5L4 14z',
  trash: 'M4 6h16 M9 6V3.5h6V6 M6 6l1 14.5h10L18 6 M10 10v7 M14 10v7',
  copy: 'M9 9h11v11H9z M15 9V4H4v11h5',
  clock: 'M12 7.5v5l3 1.8 M20.5 12a8.5 8.5 0 1 0-17 0 8.5 8.5 0 0 0 17 0',
  shield: 'M12 2.5l7.5 2.8v5.7c0 5.6-7.5 10.5-7.5 10.5S4.5 16.6 4.5 11V5.3z M8.5 11.5l2.5 2.5 4.5-4.5',
  info: 'M12 11v5.5 M12 7.2h.01 M21 12a9 9 0 1 0-18 0 9 9 0 0 0 18 0',
  refresh: 'M20 8a8.5 8.5 0 1 0 1 7.5 M20 2.5V8h-5.5',
  search: 'M20.5 20.5l-4.8-4.8 M17.5 10a7.5 7.5 0 1 0-15 0 7.5 7.5 0 0 0 15 0',
  globe: 'M20.5 12a8.5 8.5 0 1 0-17 0 8.5 8.5 0 0 0 17 0 M3.5 12h17 M12 3.5c4.5 4.5 4.5 12.5 0 17-4.5-4.5-4.5-12.5 0-17',
  zap: 'M13 2.5L4.5 13.5h6.5l-1 8 8.5-11h-6.5z',
  save: 'M5 3.5h11l3.5 3.5v13.5H5z M8 3.5v5.5h7V3.5 M8 14.5h8v6H8z',
  diagnostic: 'M3.5 12h4l2.2-6 4.6 12 2.2-6h4',
  sun: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8 M12 2.5v2 M12 19.5v2 M4.9 4.9l1.4 1.4 M17.7 17.7l1.4 1.4 M2.5 12h2 M19.5 12h2 M4.9 19.1l1.4-1.4 M17.7 6.3l1.4-1.4',
  moon: 'M19.5 14.5A7.8 7.8 0 0 1 9.5 4.5a8 8 0 1 0 10 10z',
  monitor: 'M3.5 4.5h17v11.5h-17z M8.5 20h7 M12 16v4',
  tray: 'M4 13.5h16v6H4z M12 4v8 M8.5 8.5L12 12l3.5-3.5',
  lock: 'M6.5 10.5h11v9.5h-11z M8.5 10.5V7.5a3.5 3.5 0 0 1 7 0v3',
  folder: 'M3.5 6h6l2 2.5h9v10.5h-17z',
}
</script>

<template>
  <svg :width="size ?? 16" :height="size ?? 16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="paths[name] ?? paths.info" /></svg>
</template>
