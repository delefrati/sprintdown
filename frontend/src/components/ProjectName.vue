<script setup lang="ts">
// ProjectName is the header's place for the project: its name for now, and
// the project switcher once one sprintdown shows several (SPD-29).
import { board } from "../store";
</script>

<template>
  <span id="repo-name">{{ board?.name }}</span>
</template>
