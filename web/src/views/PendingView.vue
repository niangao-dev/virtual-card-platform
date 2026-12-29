<script setup lang="ts">
import { useRoute } from 'vue-router'
const route = useRoute()
</script>

<template>
  <div class="page-head"><h1>{{ route.meta.title }}</h1></div>
  <p class="panel state-row muted">这个页面还在开发中。</p>
</template>
