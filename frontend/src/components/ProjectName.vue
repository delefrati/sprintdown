<script setup lang="ts">
// ProjectName is the header's place for the project: its name. Each project is
// a serve of its own, on its own port.
import { board } from "../store";
</script>

<template>
  <span id="repo-name">{{ board?.name }}</span>
</template>
