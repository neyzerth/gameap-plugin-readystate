<template>
  <component
    :is="ui.NAlert"
    v-if="ui.NAlert"
    class="as-alert"
    :type="type"
    :bordered="false"
    :show-icon="true"
    :closable="false"
  >
    <slot>{{ title }}</slot>
  </component>
  <p v-else class="as-alert" :data-type="type" role="alert">
    <slot>{{ title }}</slot>
  </p>
</template>

<script setup>
import { naive } from './naive.js'

// Banner backed by the panel's NAlert (error/warning/success/info) instead of
// a loose <p> for error/success messages.
defineProps({
  type: { type: String, default: 'info' },
  title: { type: String, default: '' },
})
const ui = naive()
</script>
