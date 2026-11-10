<script setup lang="ts">
// SprintDialog is what comes before closing or starting a sprint. Nothing changes
// until it's confirmed.
import { computed, onMounted, onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import Avatar from "./Avatar.vue";
import { notices, sendChange } from "../moves";
import {
  candidates, closingEnd, firstPlanned, keepPickable, lastFinishedPoints, localDay, nextSprint, openTickets, sprintCounts, sprintPoints,
} from "../sprintActions";
import { inOrder, loadedBoard as b, names, sortedTickets } from "../store";
import { boardPath, ownerText, points, sprintLabel, ticketCount } from "../tickets";
import type { Sprint } from "../types";

// closing is the sprint that closes. Without it, one only starts.
const props = defineProps<{ closing?: Sprint }>();
const emit = defineEmits<{ done: [] }>();
const router = useRouter();

const today = localDay(new Date());
const closingKey = props.closing ? String(props.closing.number) : "";
const counts = props.closing ? sprintCounts(b.value, closingKey) : null;
const open = props.closing ? openTickets(b.value, closingKey) : [];
const next = nextSprint(b.value, props.closing, today);
const planned = firstPlanned(b.value);

const startNext = ref(true);
const start = ref(next.start);
const end = ref(next.end);
const goal = ref(next.goal);

// destinations are where the open tickets can go, the first being the default.
const destinations = computed((): [string, string][] => {
  const to = startNext.value ? String(next.number) : planned ? String(planned.number) : "";
  return [...(to ? [[to, sprintLabel(to)] as [string, string]] : []), ["backlog", "Backlog"]];
});
const chosenTo = ref<string | null>(null);
const openTo = computed({
  get: () => (chosenTo.value !== null && destinations.value.some(([v]) => v === chosenTo.value) ? chosenTo.value : destinations.value[0]![0]),
  set: (v: string) => { chosenTo.value = v; },
});

const backlog = computed(() => inOrder(sortedTickets.value.filter((t) => t.sprint === "backlog")));
const picked = ref(new Set<string>());
const offered = computed(() => candidates(b.value, backlog.value, picked.value));
function togglePick(id: string) {
  const next = new Set(picked.value);
  if (!next.delete(id)) next.add(id);
  picked.value = keepPickable(b.value, backlog.value, next);
}
const pickedInOrder = computed(() => offered.value.map((c) => c.ticket).filter((t) => picked.value.has(t.id)));

// planning is the total going in the sprint that starts, against the guide.
const planning = computed(() => {
  const carried = openTo.value === String(next.number) ? points(open) : 0;
  return points(pickedInOrder.value) + (next.planned ? sprintPoints(b.value, String(next.number)) : 0) + carried;
});
const guide = lastFinishedPoints(b.value, props.closing);

const datesOK = computed(() => !startNext.value || (!!start.value && !!end.value && end.value >= start.value));
const busy = ref(false);
const error = ref("");

function seen(sp: Sprint) {
  return { number: sp.number, state: sp.state, start: sp.start, end: sp.end, goal: sp.goal };
}

async function confirm() {
  busy.value = true;
  error.value = "";
  try {
    const starting = startNext.value;
    const close = props.closing ? { number: props.closing.number, end: closingEnd(props.closing, today) } : undefined;
    const sprints = [props.closing, starting && next.planned ? planned : undefined].filter((s): s is Sprint => !!s);
    const { notice, answer } = await sendChange("/api/sprints/run", {
      seen: sprints.map(seen),
      ...(close ? { close } : {}),
      ...(starting ? { next: { number: next.number, planned: next.planned, start: start.value, end: end.value, goal: goal.value.trim() } } : {}),
      ...(open.length ? { open_to: openTo.value } : {}),
      ...(starting && pickedInOrder.value.length ? { pick: pickedInOrder.value.map((t) => t.id) } : {}),
    }, { failed: "Couldn't change the sprints", done: "Changed the sprints" });
    if (notice?.kind === "error") {
      error.value = notice.text;
      return;
    }
    const number = starting ? next.number : props.closing!.number;
    if (answer?.undo) {
      notices.set("sprints", {
        kind: notice ? "warn" : "info",
        text: notice ? notice.text : `Sprint ${number} ${starting ? "started" : "closed"}.`,
        undo: answer.undo,
      });
    }
    emit("done");
    if (starting) await router.push(boardPath(String(next.number)));
  } finally {
    busy.value = false;
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape" && !busy.value) emit("done");
}
onMounted(() => document.addEventListener("keydown", onKey));
onUnmounted(() => document.removeEventListener("keydown", onKey));
</script>

<template>
  <div class="dialog-back">
    <form class="dialog sprint-dialog" role="dialog" aria-modal="true" :aria-label="closing ? 'Close sprint' : 'Start sprint'" @submit.prevent="confirm">
      <h2>{{ closing ? `Close Sprint ${closing.number}` : `Start Sprint ${next.number}` }}</h2>

      <p v-if="closing && counts" class="closing-counts">
        {{ ticketCount(counts.doneTickets) }} and {{ counts.donePoints }} points done,
        {{ ticketCount(counts.openTickets) }} and {{ counts.openPoints }} points open.
      </p>
      <label v-if="closing" class="check"><input v-model="startNext" type="checkbox" name="start-next"> Start the next sprint too</label>

      <fieldset v-if="startNext" class="next-sprint">
        <legend>Sprint {{ next.number }} ({{ next.planned ? "planned" : "new" }})</legend>
        <label>Start <input v-model="start" type="date" name="start" required></label>
        <label>End <input v-model="end" type="date" name="end" required></label>
        <label class="wide">Goal <input v-model="goal" name="goal"></label>
        <p v-if="!datesOK" class="banner error">The end can't be before the start.</p>
      </fieldset>

      <label v-if="open.length" class="open-to">{{ ticketCount(open.length) }} still open: move to
        <select v-model="openTo" name="open-to">
          <option v-for="[v, text] in destinations" :key="v" :value="v">{{ text }}</option>
        </select>
      </label>

      <section v-if="startNext && offered.length" class="picks">
        <h3>Add from the backlog</h3>
        <ul>
          <li v-for="c in offered" :key="c.ticket.path">
            <label>
              <input type="checkbox" :value="c.ticket.id" :checked="picked.has(c.ticket.id)" :disabled="!!c.waits.length" @change="togglePick(c.ticket.id)">
              <span class="pick-id">{{ c.ticket.id }}</span> {{ c.ticket.title }}
            </label>
            <span class="pick-meta muted">
              <template v-if="c.ticket.points != null">{{ c.ticket.points }} pts</template>
              <span v-if="c.ticket.owner" class="who"><Avatar :owner="c.ticket.owner" /> {{ ownerText(c.ticket.owner, names) }}</span>
              <span v-if="c.waits.length" class="waits">waits on {{ c.waits.join(", ") }}</span>
            </span>
          </li>
        </ul>
      </section>
      <p v-if="startNext" class="muted planning">
        {{ planning }} points in the sprint<template v-if="guide !== null">, and the last finished sprint got {{ guide }} done</template>.
      </p>

      <p v-if="error" class="banner error">{{ error }}</p>
      <div class="dialog-buttons">
        <button type="submit" :disabled="busy || !datesOK">
          {{ busy ? "Working…" : closing ? (startNext ? `Close, and start Sprint ${next.number}` : "Close sprint") : "Start sprint" }}
        </button>
        <button type="button" :disabled="busy" @click="emit('done')">Cancel</button>
      </div>
    </form>
  </div>
</template>
