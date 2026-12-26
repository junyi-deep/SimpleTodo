import { createApp } from "vue";
import { createPinia } from "pinia";
import App from "./App.vue";
import "./style.css";
import "./styles/visual-system.css";
import { vMotion, vComplete } from "./composables/motion";
import { vSparks } from "./composables/typingStars";
import "./styles/workspace.css";
import { installTooltips } from "./composables/tooltips";
installTooltips();
createApp(App)
  .use(createPinia())
  .directive("sparks", vSparks)
  .directive("motion", vMotion)
  .directive("complete", vComplete)
  .mount("#app");
