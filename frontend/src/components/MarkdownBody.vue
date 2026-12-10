<script setup lang="ts">
// MarkdownBody shows a ticket's body, or a markdown file in the repo, as the
// server rendered it, with the files it links to filled in (see files.ts). A
// link to a markdown file opens it rendered over the page. Given the route of
// the page it's on, it marks its parts with links to them (see parts.ts).
import { onBeforeUnmount, ref, shallowRef, watch } from "vue";
import { api } from "../api";
import { showFiles, type LocalFile, type OpenedFile } from "../files";
import { markParts } from "../parts";
import FileView from "./FileView.vue";

// A class given to it goes on the body, not on the file opened over it.
defineOptions({ inheritAttrs: false });

// local are the page's own copies of files not saved yet, by path. page is the
// route of the page whose body it is, such as /ticket/SPD-1, for the links to
// its parts.
const props = defineProps<{ html: string; local?: ReadonlyMap<string, LocalFile>; page?: string }>();
// open-part is a plain click on a part's mark, with its name. rendered is the
// body's element each time it has new HTML, and null when it goes.
const emit = defineEmits<{ "open-part": [name: string]; rendered: [el: HTMLElement | null] }>();

const el = ref<HTMLElement | null>(null);
// opened is the markdown file open over the page.
const opened = shallowRef<OpenedFile | null>(null);
let undo = () => {};
// After the DOM has the new HTML, so its links are the ones filled in.
watch([() => props.html, () => props.local, () => props.page, el], () => {
  undo();
  const root = el.value;
  if (!root) {
    undo = () => {};
    return;
  }
  const undoFiles = showFiles(root, api, URL, props.local, (f) => { opened.value = f; });
  const undoParts = props.page ? markParts(root, props.page, (name) => emit("open-part", name)) : () => {};
  undo = () => { undoFiles(); undoParts(); };
  emit("rendered", root);
}, { flush: "post" });
onBeforeUnmount(() => {
  undo();
  emit("rendered", null);
});
</script>

<template>
  <!-- Rendered by the server from markdown, with raw HTML left out. -->
  <div ref="el" class="markdown" v-bind="$attrs" v-html="html"></div>
  <FileView v-if="opened" :file="opened" @close="opened = null" />
</template>
