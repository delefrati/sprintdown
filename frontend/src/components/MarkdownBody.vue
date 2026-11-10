<script setup lang="ts">
// MarkdownBody shows a ticket's body as the server rendered it, with the files
// kept with the ticket filled in (see files.ts).
import { onBeforeUnmount, ref, watch } from "vue";
import { showFiles } from "../files";

const props = defineProps<{ html: string }>();

const el = ref<HTMLElement | null>(null);
let undo = () => {};
// After the DOM has the new HTML, so its links are the ones filled in.
watch([() => props.html, el], () => {
  undo();
  undo = el.value ? showFiles(el.value) : () => {};
}, { flush: "post" });
onBeforeUnmount(() => undo());
</script>

<template>
  <!-- Rendered by the server from markdown, with raw HTML left out. -->
  <div ref="el" class="markdown" v-html="html"></div>
</template>
