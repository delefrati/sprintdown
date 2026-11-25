<script setup lang="ts">
// MarkdownBody shows a ticket's body as the server rendered it, with the files
// kept with the ticket filled in (see files.ts). A link to a markdown file opens
// it rendered over the page.
import { onBeforeUnmount, ref, shallowRef, watch } from "vue";
import { api } from "../api";
import { showFiles, type LocalFile, type OpenedFile } from "../files";
import FileView from "./FileView.vue";

// A class given to it goes on the body, not on the file opened over it.
defineOptions({ inheritAttrs: false });

// local are the page's own copies of files not saved yet, by path.
const props = defineProps<{ html: string; local?: ReadonlyMap<string, LocalFile> }>();

const el = ref<HTMLElement | null>(null);
// opened is the markdown file open over the page.
const opened = shallowRef<OpenedFile | null>(null);
let undo = () => {};
// After the DOM has the new HTML, so its links are the ones filled in.
watch([() => props.html, () => props.local, el], () => {
  undo();
  undo = el.value ? showFiles(el.value, api, URL, props.local, (f) => { opened.value = f; }) : () => {};
}, { flush: "post" });
onBeforeUnmount(() => undo());
</script>

<template>
  <!-- Rendered by the server from markdown, with raw HTML left out. -->
  <div ref="el" class="markdown" v-bind="$attrs" v-html="html"></div>
  <FileView v-if="opened" :file="opened" @close="opened = null" />
</template>
