<script setup lang="ts">
// FileView shows a markdown file rendered, over the page, as an image opens
// full size from the attachments: closed with Close, Escape or a click beside
// it, with a Download button that saves it as clicking it did before. The
// server rendered it with raw HTML left out (see files.ts).
//
// A file in the repo has its links resolved from its own folder, so they lead
// as a body's do: its images show, a link to another markdown file opens that
// one here in its place, so one doc's links can be followed to the next, any
// other file downloads, and a ticket's link opens the ticket. It opens at the
// part its link leads to, and a link to one of its parts, or a part's mark,
// scrolls there, without leaving the page under it. Following a link to
// another page, such as a ticket's, closes it.
import { nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from "vue";
import { useRoute } from "vue-router";
import { api } from "../api";
import { fetchFile, fileRoute, save, showFiles, stayOnPage, type OpenedFile } from "../files";
import { findPart, markParts, showPart } from "../parts";

const props = defineProps<{ file: OpenedFile }>();
const emit = defineEmits<{ close: [] }>();

// shown is the file the dialog shows: the one it opened with, or one a link
// in it opened since.
const shown = shallowRef<OpenedFile>(props.file);
watch(() => props.file, (f) => { shown.value = f; });

// The page under it stays mounted when a link leads to another ticket.
const route = useRoute();
watch(() => route?.fullPath, () => emit("close"));

const close = ref<HTMLButtonElement | null>(null);
const body = ref<HTMLElement | null>(null);
const error = ref("");
const made: string[] = [];

function hide() {
  emit("close");
  props.file.opener.focus();
}

async function download() {
  error.value = "";
  const f = shown.value;
  try {
    const blob = await fetchFile(f.rel, f.local);
    const url = URL.createObjectURL(blob);
    made.push(url);
    save(document, url, f.name);
  } catch {
    error.value = `Couldn't download ${f.name}: it isn't in the repo, or the server can't be reached.`;
  }
}

function showPartNamed(name: string) {
  const part = body.value && findPart(body.value, name);
  if (part) showPart(part);
}

// After the DOM has the file's HTML, fill in its files and mark its parts, and
// show the part its link leads to.
let undo = () => {};
watch([shown, body], () => {
  undo();
  const root = body.value;
  if (!root) {
    undo = () => {};
    return;
  }
  const f = shown.value;
  const undoFiles = showFiles(root, api, URL, undefined, (next) => {
    error.value = "";
    shown.value = { ...next, opener: props.file.opener };
    // The link that opened it goes with the file it was in.
    close.value?.focus({ preventScroll: true });
  });
  const undoParts = markParts(root, fileRoute(f.rel), showPartNamed);
  undo = () => { undoFiles(); undoParts(); };
  if (f.part) showPartNamed(f.part);
  else root.closest(".dialog-back")?.scrollTo?.({ top: 0 });
}, { flush: "post" });

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") hide();
}
onMounted(async () => {
  document.addEventListener("keydown", onKey);
  await nextTick();
  // Without scrolling, which would take the dialog from the part it opened at.
  close.value?.focus({ preventScroll: true });
});
onUnmounted(() => {
  undo();
  document.removeEventListener("keydown", onKey);
  for (const u of made) URL.revokeObjectURL(u);
});
</script>

<template>
  <div class="dialog-back file-view" @click.self="hide">
    <section class="dialog" role="dialog" aria-modal="true" :aria-label="shown.name">
      <div class="file-head">
        <h2>{{ shown.name }}</h2>
        <button type="button" class="download" @click="download">Download</button>
        <button ref="close" type="button" class="close" @click="hide">Close</button>
      </div>
      <p v-if="error" class="banner error">{{ error }}</p>
      <!-- Rendered by the server from markdown, with raw HTML left out. -->
      <div ref="body" class="markdown" @click="stayOnPage" v-html="shown.html"></div>
    </section>
  </div>
</template>
