<script setup lang="ts">
// FilePage is a file kept with a ticket on a page of its own, #/file/<path>, where
// a link to it leads when it's opened on its own, such as in a new tab. It reads
// the file with the token the page keeps, as the ticket page does: a markdown
// file rendered by the server, a shown image from a blob: URL, and any other file
// with only a Download button, which saves it and never opens it (see files.ts).
import { computed, onUnmounted, shallowRef, watchEffect } from "vue";
import { useRoute } from "vue-router";
import { api } from "../api";
import { fetchFile, fileName, fileURL, isMarkdown, isTicketFile, renderFile, save, stayOnPage } from "../files";

type Shown =
  | { kind: "loading" }
  | { kind: "markdown"; html: string }
  | { kind: "image"; src: string }
  | { kind: "other" }
  | { kind: "missing" }
  | { kind: "error"; text: string };

const route = useRoute();
const rel = computed(() => [route.params.path].flat().join("/"));
const name = computed(() => fileName(rel.value));
const shown = shallowRef<Shown>({ kind: "loading" });
const error = shallowRef("");
const made: string[] = [];

function blobURL(blob: Blob): string {
  const u = URL.createObjectURL(blob);
  made.push(u);
  return u;
}

const cantReach = "can't reach the sprintdown server";

async function load(path: string): Promise<Shown> {
  if (!isTicketFile(path)) return { kind: "missing" };
  if (isMarkdown(fileName(path))) {
    const html = await renderFile(path);
    if (html !== null) return { kind: "markdown", html };
  }
  try {
    const res = await api(fileURL(path), { method: "HEAD" });
    if (res.status === 404) return { kind: "missing" };
    if (!res.ok) return { kind: "error", text: `Couldn't read ${fileName(path)}: the server answered ${res.status}.` };
    if (!(res.headers.get("Content-Type") ?? "").startsWith("image/")) return { kind: "other" };
    return { kind: "image", src: blobURL(await fetchFile(path)) };
  } catch {
    return { kind: "error", text: `Couldn't read ${fileName(path)}: ${cantReach}.` };
  }
}

watchEffect(async () => {
  const path = rel.value;
  document.title = name.value + " · sprintdown";
  shown.value = { kind: "loading" };
  error.value = "";
  const s = await load(path);
  if (path === rel.value) shown.value = s;
});

const canDownload = computed(() => !["missing", "loading"].includes(shown.value.kind));

async function download() {
  error.value = "";
  try {
    save(document, blobURL(await fetchFile(rel.value)), name.value);
  } catch {
    error.value = `Couldn't download ${name.value}: it isn't in the repo, or ${cantReach}.`;
  }
}

onUnmounted(() => {
  for (const u of made) URL.revokeObjectURL(u);
});
</script>

<template>
  <article class="file-page">
    <div class="file-head">
      <h1>{{ name }}</h1>
      <button v-if="canDownload" type="button" class="download" @click="download">Download</button>
    </div>
    <p v-if="error" class="banner error">{{ error }}</p>
    <p v-if="shown.kind === 'loading'" class="muted">Loading…</p>
    <!-- Rendered by the server from markdown, with raw HTML left out. -->
    <div v-else-if="shown.kind === 'markdown'" class="markdown" @click="stayOnPage" v-html="shown.html"></div>
    <img v-else-if="shown.kind === 'image'" class="file-image" :src="shown.src" :alt="name">
    <p v-else-if="shown.kind === 'other'" class="muted">{{ name }} isn't shown in the page. Download saves it.</p>
    <p v-else-if="shown.kind === 'missing'" class="muted">Missing: {{ rel }} isn't in the repo.</p>
    <p v-else class="banner error">{{ shown.text }}</p>
  </article>
</template>
