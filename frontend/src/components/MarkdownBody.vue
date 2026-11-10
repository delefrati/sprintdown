<script setup lang="ts">
// MarkdownBody shows a ticket's body as the server rendered it, with the files
// kept with the ticket filled in (see files.ts).
import { onBeforeUnmount, ref, watch } from "vue";
import { api } from "../api";
import { showFiles, type LocalFile } from "../files";

// local are the page's own copies of files not saved yet, by path.
const props = defineProps<{ html: string; local?: ReadonlyMap<string, LocalFile> }>();

const el = ref<HTMLElement | null>(null);
let undo = () => {};
// After the DOM has the new HTML, so its links are the ones filled in.
watch([() => props.html, () => props.local, el], () => {
  undo();
  undo = el.value ? showFiles(el.value, api, URL, props.local) : () => {};
}, { flush: "post" });
onBeforeUnmount(() => undo());
</script>

<template>
  <!-- Rendered by the server from markdown, with raw HTML left out. -->
  <div ref="el" class="markdown" v-html="html"></div>
</template>
