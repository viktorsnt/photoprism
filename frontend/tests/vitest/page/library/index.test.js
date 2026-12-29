import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { flushPromises, shallowMount } from "@vue/test-utils";
import { Mock } from "../../fixtures";
import $notify from "common/notify";
import PPageIndex from "page/library/index.vue";

// indexContext returns a stub component context for startIndexing.
const indexContext = () => ({ settings: { index: { path: "/", rescan: false } }, cleanup: false });

describe("page/library/index.vue", () => {
  let notifyError;

  beforeEach(() => {
    Mock.resetHistory();
    vi.spyOn($notify, "blockUI").mockImplementation(() => {});
    vi.spyOn($notify, "unblockUI").mockImplementation(() => {});
    notifyError = vi.spyOn($notify, "error").mockImplementation(() => {});
  });

  afterEach(() => {
    Mock.resetHandlers();
    vi.restoreAllMocks();
  });

  describe("startIndexing", () => {
    it("shows only the server message when a migration is in progress", async () => {
      Mock.onPost("api/v1/index").reply(409, { code: 409, error: "A migration is in progress" });
      const ctx = indexContext();

      PPageIndex.methods.startIndexing.call(ctx);
      await flushPromises();

      expect(notifyError).toHaveBeenCalledWith("A migration is in progress");
      expect(notifyError).not.toHaveBeenCalledWith("Indexing failed");
      expect(ctx.busy).toBe(false);
    });
    it("reports other failures as failed indexing", async () => {
      Mock.onPost("api/v1/index").reply(500, { code: 500, error: "Something went wrong" });

      PPageIndex.methods.startIndexing.call(indexContext());
      await flushPromises();

      expect(notifyError).toHaveBeenCalledWith("Indexing failed");
    });
  });

  describe("volumes", () => {
    const url = "api/v1/folders/originals";

    // listContext returns a stub component context for the folder menu.
    const listContext = (path = "/") => {
      const root = { path: "/", name: "All originals" };
      return {
        ...PPageIndex.methods,
        settings: { index: { path } },
        loading: false,
        root,
        dirs: [root],
        volumes: [],
        $util: { truncate: (s) => s },
        $gettext: (s) => s,
      };
    };

    // reply sets the folders and volumes the server returns.
    const reply = (folders, volumes) => Mock.onGet(url).reply(200, { folders: folders.map((Path) => ({ Path })), volumes });

    it("marks connected and disconnected volumes", async () => {
      reply(["2020", "usb1", "usb1/a"], [
        { name: "usb1", connected: true },
        { name: "usb2", connected: false },
      ]);
      const ctx = listContext();

      await ctx.loadDirs();

      expect(ctx.dirs).toEqual([
        ctx.root,
        { path: "2020", name: "/2020" },
        { path: "usb1", name: "/usb1", props: { prependIcon: "mdi-harddisk" } },
        { path: "usb1/a", name: "/usb1/a" },
        { path: "usb2", name: "/usb2 (Disconnected)", props: { disabled: true, prependIcon: "mdi-harddisk" } },
      ]);
      expect(ctx.loading).toBe(false);
    });
    it("lists only folders if there are no volumes", async () => {
      reply(["2020"], undefined);
      const ctx = listContext();

      await ctx.loadDirs();

      expect(ctx.dirs).toEqual([ctx.root, { path: "2020", name: "/2020" }]);
    });
    it("keeps a selected folder on a disconnected volume", async () => {
      reply([], [{ name: "usb2", connected: false }]);
      const ctx = listContext("usb2/a");

      await ctx.loadDirs();

      expect(ctx.settings.index.path).toBe("usb2/a");
      expect(ctx.isDisconnected("usb2/a")).toBe(true);
      expect(ctx.isDisconnected("usb22")).toBe(false);
      expect(ctx.dirs.at(-1).name).toBe("/usb2/a (Disconnected)");
    });
    it("resets a selected folder that no longer exists", async () => {
      reply(["2020"], []);
      const ctx = listContext("2019");

      await ctx.loadDirs();

      expect(ctx.settings.index.path).toBe("/");
    });
    it("reloads each time the menu opens", async () => {
      reply(["2020"], []);
      const ctx = listContext();

      ctx.onMenu(true);
      await flushPromises();
      ctx.onMenu(false);
      ctx.onMenu(true);
      await flushPromises();

      expect(Mock.history.get.filter((r) => r.url.endsWith("folders/originals"))).toHaveLength(2);
    });
    it("disables start for a disconnected selection", async () => {
      Mock.onGet("api/v1/config").reply(200, {});
      reply([], [{ name: "usb2", connected: false }]);
      const wrapper = shallowMount(PPageIndex, {
        global: {
          renderStubDefaultSlot: true,
          mocks: {
            $config: {
              loading: () => false,
              load: () => Promise.resolve(),
              getSettings: () => ({ index: { path: "usb2", rescan: false } }),
              get: () => false,
              values: { count: { hidden: 0 }, disable: { settings: true } },
            },
            $session: { isAdmin: () => true },
            $event: { subscribe: () => "", unsubscribe: () => {} },
            $util: { truncate: (s) => s, stripBidiControls: (s) => s },
            $gettext: (s) => s,
            $isRtl: false,
          },
        },
      });
      const start = () => wrapper.find(".action-index").attributes("disabled");

      await flushPromises();
      expect(start()).toBe("true");

      wrapper.vm.settings.index.path = "/";
      await wrapper.vm.$nextTick();
      expect(start()).toBe("false");
      wrapper.unmount();
    });
  });
});
