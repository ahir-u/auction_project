import { useEffect, useState } from "react";
import { useMarketplace } from "./useMarketplace";

export function useNotificationResource(path, refreshEvents) {
  const request = useMarketplace();
  const [result, setResult] = useState(null);

  useEffect(() => {
    if (!path || !refreshEvents) return;
    const controller = new AbortController();
    const { signal } = controller;
    let pending = false;
    let queued = false;

    async function refresh() {
      if (signal.aborted) return;
      if (pending) {
        queued = true;
        return;
      }
      pending = true;
      queued = false;
      try {
        const data = await request(path, { signal });
        if (!signal.aborted && !queued) setResult({ path, refreshEvents, data });
      } catch (error) {
        if (!signal.aborted && !queued) {
          setResult((previous) => ({
            path,
            refreshEvents,
            data: previous?.path === path && previous.refreshEvents === refreshEvents ? previous.data : undefined,
            error: error.message,
          }));
        }
      } finally {
        pending = false;
        if (!signal.aborted && queued && !document.hidden) {
          void refresh();
        }
      }
    }

    void refresh();
    refreshEvents.addEventListener("refresh", refresh);
    return () => {
      controller.abort();
      refreshEvents.removeEventListener("refresh", refresh);
    };
  }, [path, refreshEvents, request]);

  const current = result?.path === path && result.refreshEvents === refreshEvents ? result : null;
  return { data: current?.data, error: current?.error, loading: !!path && !current };
}
