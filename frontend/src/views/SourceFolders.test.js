import { createApp } from "vue";
import { afterEach, expect, it, vi } from "vitest";
import SourceFolders from "./SourceFolders.vue";
import { getters, mutations, state } from "@/store/index.ts";

vi.unmock("@/store");
vi.mock("@/api/utils.ts", async (original) => ({
  ...(await original()),
  fetchJSON: vi.fn(async () => []),
}));

let app;
afterEach(() => app?.unmount());

it("drops the theme enforced by a share visited earlier", () => {
  mutations.setShareData({ hash: "abc", enforceDarkLightMode: "dark" });
  expect(getters.isDarkMode()).toBe(true);
  app = createApp(SourceFolders);
  app.config.globalProperties.$t = (key) => key;
  app.mount(document.createElement("div"));
  expect(state.shareInfo).toMatchObject({ hash: "", enforceDarkLightMode: "" });
});
