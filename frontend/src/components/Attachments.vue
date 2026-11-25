<script setup lang="ts">
// Attachments lists the files kept with a ticket that its body links to, so
// they're in one place. Each is filled in as a body's are (see files.ts): an
// image has a thumbnail, which opens it full size in the page, a markdown file
// opens rendered over it, and any other file is saved when clicked.
import { nextTick, onBeforeUnmount, onUnmounted, ref, shallowRef, watch } from "vue";
import { api } from "../api";
import { fileSize, MISSING, showFiles, type LocalFile, type OpenedFile } from "../files";
import type { Attachment } from "../types";
import FileView from "./FileView.vue";

// local are the page's own copies of files not saved yet, by path, which the
// list marks so. title is the list's heading.
const props = withDefaults(defineProps<{ files: Attachment[]; local?: ReadonlyMap<string, LocalFile>; title?: string }>(), {
  local: () => new Map(), title: "Attachments",
});

const list = ref<HTMLElement | null>(null);
let undo = () => {};
// After the DOM has the new list, so its files are the ones filled in.
watch([() => props.files, () => props.local, list], () => {
  undo();
  shown.value = null;
  undo = list.value ? showFiles(list.value, api, URL, props.local, (f) => { opened.value = f; }) : () => {};
}, { flush: "post" });

// opened is the markdown file open over the page.
const opened = shallowRef<OpenedFile | null>(null);
onBeforeUnmount(() => undo());

// shown is the image open full size, from its thumbnail's blob: URL.
const shown = shallowRef<{ src: string; name: string } | null>(null);
const close = ref<HTMLButtonElement | null>(null);
let opener: HTMLElement | null = null;

async function open(e: MouseEvent, name: string) {
  const button = e.currentTarget as HTMLElement;
  const img = button.querySelector("img");
  // Not before it has loaded, nor when it's missing.
  if (!img || !img.src.startsWith("blob:") || img.classList.contains(MISSING)) return;
  opener = button;
  shown.value = { src: img.src, name };
  await nextTick();
  close.value?.focus();
}

function hide() {
  shown.value = null;
  opener?.focus();
  opener = null;
}

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape" && shown.value) hide();
}
document.addEventListener("keydown", onKey);
onUnmounted(() => document.removeEventListener("keydown", onKey));
</script>

<template>
  <section v-if="files.length" class="attachments">
    <h2>{{ title }}</h2>
    <ul ref="list">
      <li v-for="f in files" :key="f.path" :class="{ missing: f.missing }">
        <template v-if="f.missing">
          <span class="name">{{ f.name }}</span>
          <span class="muted">missing: {{ f.path }} isn't in the repo</span>
        </template>
        <template v-else-if="f.image">
          <button type="button" class="thumb" :title="'Open ' + f.name + ' full size'" @click="open($event, f.name)">
            <img src="" :alt="f.name" :data-file="f.path">
          </button>
          <span class="name">{{ f.name }}</span>
          <span class="muted">{{ fileSize(f.size) }}{{ local.has(f.path) ? " · not saved yet" : "" }}</span>
        </template>
        <template v-else>
          <a class="name" :href="'./' + f.path" :data-file="f.path">{{ f.name }}</a>
          <span class="muted">{{ fileSize(f.size) }}{{ local.has(f.path) ? " · not saved yet" : "" }}</span>
        </template>
      </li>
    </ul>
  </section>
  <div v-if="shown" class="dialog-back image-view" @click.self="hide">
    <figure role="dialog" aria-modal="true" :aria-label="shown.name">
      <img :src="shown.src" :alt="shown.name">
      <figcaption>
        <span>{{ shown.name }}</span>
        <button ref="close" type="button" @click="hide">Close</button>
      </figcaption>
    </figure>
  </div>
  <FileView v-if="opened" :file="opened" @close="opened = null" />
</template>
