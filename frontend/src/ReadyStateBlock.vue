<template>
  <div v-if="entry" class="rs-block">
    <GStatusBadge :status="badge.status" :text="badge.text" />
    <span v-if="hint" class="rs-hint">{{ hint }}</span>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { GStatusBadge } from '@gameap/ui'
import { getServerState } from './api.js'

// serverId and server arrive from the server-control-blocks slot context.
const props = defineProps({
  serverId: { type: [Number, String], default: null },
  server: { type: Object, default: null },
})

const entry = ref(null)
let timer = null

const POLL_MS = 5000

function fmtDuration(sec) {
  const s = Math.max(0, Math.floor(sec || 0))
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  const r = s % 60
  return r ? `${m}m ${r}s` : `${m}m`
}

const badge = computed(() => {
  const e = entry.value
  if (!e) return { status: 'unknown', text: '' }
  switch (e.state) {
    case 'starting':
      return { status: 'working', text: 'Cargando…' }
    case 'ready':
      return { status: 'success', text: 'Listo' }
    case 'failed':
      return { status: 'error', text: 'Falló al cargar' }
    case 'stopped':
      return { status: 'error', text: 'Apagado' }
    default:
      return { status: 'unknown', text: 'Estado desconocido' }
  }
})

const hint = computed(() => {
  const e = entry.value
  if (!e) return ''
  const now = Math.floor(Date.now() / 1000)
  if (e.state === 'starting' && e.since) {
    return `llevando ${fmtDuration(now - e.since)}`
  }
  if (e.state === 'ready' && e.since && e.ready_at) {
    return `cargó en ${fmtDuration(e.ready_at - e.since)}`
  }
  return ''
})

async function refresh() {
  const id = props.serverId ?? props.server?.id
  if (id == null) return
  const next = await getServerState(id)
  if (next) entry.value = next
}

onMounted(() => {
  refresh()
  timer = setInterval(refresh, POLL_MS)
})

onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})
</script>

<style scoped>
.rs-block {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  margin: 0.75rem 0;
}
.rs-hint {
  opacity: 0.7;
  font-size: 0.875rem;
}
</style>
