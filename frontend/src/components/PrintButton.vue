<script setup lang="ts">
// PrintButton opens the browser's print dialog, which also saves the page as a
// PDF. The print styles in style.css leave out everything but the page's own
// content, such as the navigation and the editing controls.
function print() {
  window.print();
}
</script>

<template>
  <button type="button" class="print-button" @click="print">Print or save as PDF</button>
</template>
