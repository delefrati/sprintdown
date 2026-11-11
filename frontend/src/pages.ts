// Pages and the navigation. A page is one route, and its place in the
// navigation, if it has one, is in the same route's meta.nav. So adding a
// page takes one entry: in router.ts for the built-in pages, or a call to
// addPage for a page added while the app runs, such as a module's (see moduleHost.ts).
import { computed, ref, type Component, type ComputedRef } from "vue";
import type { Router } from "vue-router";

// NavGroup is where a page's link goes: with the main pages, or after them,
// with the plugins' pages.
export type NavGroup = "main" | "plugins";

export interface Nav {
  label: string;
  // to is where the link goes, when that isn't the route's path, such as
  // /board for /board/:sprint?.
  to?: string;
  group?: NavGroup;
  // order sorts the links in a group, lowest first.
  order: number;
  // icon is the link's icon: SVG path data, drawn as a line in a 24 by 24
  // box. On a narrow window a link with an icon shows only the icon, and one
  // without keeps its label.
  icon?: string;
  // when, if set, says whether the link shows now, such as a module's while
  // it's on. It's read in a computed, so it can read reactive state.
  when?: () => boolean;
}

declare module "vue-router" {
  interface RouteMeta {
    nav?: Nav;
  }
}

export interface Page {
  name: string;
  path: string;
  component: Component;
  nav?: Nav;
}

// NavLink is one link in the navigation.
export interface NavLink {
  name: string;
  label: string;
  to: string;
  group: NavGroup;
  icon?: string;
}

// added counts pages added while the app runs, since the router's list of
// routes isn't reactive.
const added = ref(0);

// addPage adds a page and its link to a running app.
export function addPage(router: Router, page: Page): void {
  router.addRoute({ name: page.name, path: page.path, component: page.component, meta: { nav: page.nav } });
  added.value++;
}

// navLinks is the router's pages that have a place in the navigation, in
// order.
export function navLinks(router: Router): ComputedRef<NavLink[]> {
  return computed(() => {
    void added.value;
    return router.getRoutes()
      .filter((r) => r.meta.nav && !r.aliasOf && (r.meta.nav.when?.() ?? true))
      .map((r) => ({ r, nav: r.meta.nav! }))
      .sort((a, b) => a.nav.order - b.nav.order)
      .map(({ r, nav }) => ({
        name: String(r.name ?? r.path),
        label: nav.label,
        to: nav.to ?? r.path,
        group: nav.group ?? "main",
        icon: nav.icon,
      }));
  });
}
