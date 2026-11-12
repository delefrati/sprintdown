// The page's side of modules (see the design's modules.md). Each module in the
// build has its page code in src/modules/<name>/index.ts, which Vite imports
// only when the build asks for it (see vite.config.ts), so a module that isn't
// in the build leaves no trace in the page. A module adds its pages and
// buttons here when the page starts, and they show only while the server says
// the module is on, so turning one on or off needs no reload.
import { computed, defineComponent, h, shallowRef, type Component } from "vue";
import type { Router } from "vue-router";
import modules from "virtual:sprintdown-modules";
import { api } from "./api";
import { addPage } from "./pages";
import { board } from "./store";
import type { TicketPage } from "./types";

// TicketAction is a button on the ticket page.
export interface TicketAction {
  label: string;
  run(ticket: TicketPage): void | Promise<void>;
}

// Report is the report a report button is on: a sprint's, by its number, or
// an epic's, by its label.
export type Report = { kind: "sprint"; sprint: string } | { kind: "epic"; epic: string };

// ReportAction is a button on the sprint and epic reports, next to "Print or
// save as PDF".
export interface ReportAction {
  label: string;
  run(report: Report): void | Promise<void>;
}

// ModulePage is a page a module adds. Its path is under /mod/<name>, such as
// "" for /mod/<name> or "/:id" for /mod/<name>/:id, and its link, if it has
// one, goes with the plugins' pages in the navigation. A page with a link has
// no parameter in its path, so the link can go to it.
export interface ModulePage {
  path: string;
  component: Component;
  nav?: { label: string; order?: number; icon?: string };
}

// Context is what a module's page code gets.
export interface Context {
  // name is the module's name.
  name: string;
  addPage(page: ModulePage): void;
  addTicketAction(action: TicketAction): void;
  addReportAction(action: ReportAction): void;
  // api calls the module's own routes, under /api/mod/<name>/, with the token.
  api(path: string, init?: Parameters<typeof api>[1]): Promise<Response>;
  // open goes to one of the module's pages, by its path, such as "".
  open(path: string): Promise<unknown>;
}

// PageModule is what a module's index.ts exports by default.
export interface PageModule {
  name: string;
  setup(ctx: Context): void;
}

// on is the modules the server says are on.
const on = computed(() => new Set(board.value?.modules ?? []));

// isOn says whether the server says the module is on.
export function isOn(name: string): boolean {
  return on.value.has(name);
}

const actions = shallowRef<(TicketAction & { module: string })[]>([]);

// ticketActions are the buttons for the ticket page, from the modules that
// are on.
export const ticketActions = computed(() => actions.value.filter((a) => on.value.has(a.module)));

const reports = shallowRef<(ReportAction & { module: string })[]>([]);

// reportActions are the buttons for the reports, from the modules that are on.
export const reportActions = computed(() => reports.value.filter((a) => on.value.has(a.module)));

// forgetModules drops every module's buttons, for tests that set modules up
// again.
export function forgetModules(): void {
  actions.value = [];
  reports.value = [];
}

// shownWhileOn is component, shown only while the module is on. While it's
// off, the page says so, as for a link someone kept.
function shownWhileOn(name: string, component: Component): Component {
  return defineComponent({
    name: "ModulePage",
    setup: () => () => (isOn(name) ? h(component) : h("p", { class: "muted" }, `The ${name} module is off.`)),
  });
}

// setupModules runs each module's setup, once, when the page starts.
export function setupModules(router: Router, list: PageModule[] = modules): void {
  for (const m of list) {
    let pages = 0;
    m.setup({
      name: m.name,
      addPage(p) {
        if (p.path !== "" && !p.path.startsWith("/")) throw new Error(`module ${m.name}: a page's path starts with /, not ${p.path}`);
        if (p.nav && p.path.includes(":")) throw new Error(`module ${m.name}: a page with a link can't have a parameter in its path, ${p.path}`);
        addPage(router, {
          name: `mod:${m.name}:${pages++}`,
          path: `/mod/${m.name}${p.path}`,
          component: shownWhileOn(m.name, p.component),
          nav: p.nav && {
            label: p.nav.label,
            group: "plugins",
            order: p.nav.order ?? 100,
            icon: p.nav.icon,
            when: () => isOn(m.name),
          },
        });
      },
      addTicketAction(a) {
        actions.value = [...actions.value, { ...a, module: m.name }];
      },
      addReportAction(a) {
        reports.value = [...reports.value, { ...a, module: m.name }];
      },
      api: (path, init) => api(`/api/mod/${m.name}/${path.replace(/^\//, "")}`, init),
      open: (path) => router.push(`/mod/${m.name}${path}`),
    });
  }
}
