<script setup lang="ts">
// FileView shows a markdown file kept with a ticket rendered, over the page, as
// an image opens full size from the attachments: closed with Close, Escape or a
// click beside it, with a Download button that saves it as clicking it did
// before. The server rendered it with raw HTML left out (see files.ts).
import { nextTick, onMounted, onUnmounted, ref } from "vue";
import { fetchFile, save, type OpenedFile } from "../files";

const props = defineProps<{ file: OpenedFile }>();
const emit = defineEmits<{ close: [] }>();

const close = ref<HTMLButtonElement | null>(null);
const error = ref("");
const made: string[] = [];

function hide() {
  emit("close");
  props.file.opener.focus();
}

async function download() {
  error.value = "";
  try {
    const blob = await fetchFile(props.file.rel, props.file.local);
    const url = URL.createObjectURL(blob);
    made.push(url);
    save(document, url, props.file.name);
  } catch {
    error.value = `Couldn't download ${props.file.name}: it isn't in the repo, or the server can't be reached.`;
  }
}

// A relative link leads nowhere, since the file's folder isn't the tickets dir,
// and following it would leave the page: it does nothing.
function onClick(e: MouseEvent) {
  const a = (e.target as Element | null)?.closest?.("a[href]");
  const href = a?.getAttribute("href") ?? "";
  if (a && !href.startsWith("//") && !/^[a-z][a-z0-9+.-]*:/i.test(href)) e.preventDefault();
}

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") hide();
}
onMounted(async () => {
  document.addEventListener("keydown", onKey);
  await nextTick();
  close.value?.focus();
});
onUnmounted(() => {
  document.removeEventListener("keydown", onKey);
  for (const u of made) URL.revokeObjectURL(u);
});
</script>

<template>
  <div class="dialog-back file-view" @click.self="hide">
    <section class="dialog" role="dialog" aria-modal="true" :aria-label="file.name">
      <div class="file-head">
        <h2>{{ file.name }}</h2>
        <button type="button" class="download" @click="download">Download</button>
        <button ref="close" type="button" class="close" @click="hide">Close</button>
      </div>
      <p v-if="error" class="banner error">{{ error }}</p>
      <!-- Rendered by the server from markdown, with raw HTML left out. -->
      <div class="markdown" @click="onClick" v-html="file.html"></div>
    </section>
  </div>
</template>
