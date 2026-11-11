// virtual:sprintdown-modules is the page code of the modules in the build,
// made by the modules plugin in vite.config.ts.
declare module "virtual:sprintdown-modules" {
  import type { PageModule } from "./moduleHost";
  const modules: PageModule[];
  export default modules;
}
