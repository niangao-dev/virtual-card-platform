<script setup lang="ts">
import { computed } from 'vue'
import { Monitor, Moon, Sun } from '@lucide/vue'
import { nextTheme, theme } from '@/theme'

const icon = computed(() => ({ system: Monitor, light: Sun, dark: Moon })[theme.value])
const label = computed(() => ({ system: '跟随系统', light: '浅色', dark: '深色' })[theme.value])
</script>

<template>
  <button type="button" class="icon-btn" :title="`主题：${label}`" :aria-label="`切换主题，当前${label}`" @click="nextTheme">
    <component :is="icon" :size="16" />
  </button>
</template>
