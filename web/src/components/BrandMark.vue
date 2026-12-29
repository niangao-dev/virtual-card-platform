<script setup lang="ts">
import { brand } from '@/config/brand'
</script>

<template>
  <span class="brand"><img :src="brand.logo" alt="" width="34" height="34" />{{ brand.name }}</span>
</template>

<style scoped>
.brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  font-size: 17px;
  font-weight: 700;
  white-space: nowrap;
}
img {
  border-radius: 9px;
}
</style>
