<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ total: number }>()
const page = defineModel<number>({ required: true })
const pages = computed(() => Math.max(1, Math.ceil(props.total / 20)))
</script>

<template>
  <footer>
    <span class="muted">共 {{ total }} 条</span>
    <button type="button" class="outline-btn" :disabled="page <= 1" @click="page--">上一页</button>
    <span>{{ page }} / {{ pages }}</span>
    <button type="button" class="outline-btn" :disabled="page >= pages" @click="page++">下一页</button>
  </footer>
</template>

<style scoped>
footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  flex-wrap: wrap;
  padding-top: 16px;
}
</style>
