import { useCallback, useEffect, useRef, useState } from "react";
import { useMarketplace } from "./useMarketplace";

const pollInterval = 4000;

export default function useAuctionLiveState(auctionId) {
  const request = useMarketplace();
  const [state, setState] = useState({ loading: true });
  const refreshNow = useRef(null);

  useEffect(() => {
    const path = `/api/auctions/${encodeURIComponent(auctionId)}`;
    const controller = new AbortController();
    let timer;
    let pending = false;
    let refreshQueued = false;
    let terminal = false;
    let deadlinePolled = false;
    let data;
    let receivedAt;

    function poll() {
      if (!terminal && document.visibilityState === "visible") refresh();
    }

    function schedulePoll() {
      if (terminal || document.visibilityState !== "visible") return;
      const remaining = data?.effective_status === "active"
        ? Date.parse(data.ends_at) - Date.parse(data.server_time) - (performance.now() - receivedAt)
        : Infinity;
      const nearDeadline = !deadlinePolled && remaining <= pollInterval;
      timer = setTimeout(() => {
        if (nearDeadline && document.visibilityState === "visible") deadlinePolled = true;
        poll();
      }, nearDeadline ? Math.max(50, remaining) : pollInterval);
    }

    async function refresh() {
      if (controller.signal.aborted) return;
      clearTimeout(timer);
      if (pending) {
        refreshQueued = true;
        return;
      }
      pending = true;
      try {
        const next = await request(path, { signal: controller.signal });
        if (controller.signal.aborted) return;
        data = next;
        receivedAt = performance.now();
        terminal = next.status === "ended" || next.status === "cancelled";
        if (!refreshQueued) setState({ data, receivedAt });
      } catch (error) {
        if (controller.signal.aborted) return;
        if (error.status === 404) {
          terminal = true;
          data = undefined;
        }
        setState({ data, receivedAt, error: error.message, status: error.status });
      } finally {
        pending = false;
        if (!controller.signal.aborted) {
          if (refreshQueued) {
            refreshQueued = false;
            void refresh();
          } else {
            schedulePoll();
          }
        }
      }
    }

    refreshNow.current = refresh;
    void refresh();
    window.addEventListener("focus", poll);
    window.addEventListener("online", poll);
    document.addEventListener("visibilitychange", poll);
    return () => {
      controller.abort();
      clearTimeout(timer);
      refreshNow.current = null;
      window.removeEventListener("focus", poll);
      window.removeEventListener("online", poll);
      document.removeEventListener("visibilitychange", poll);
    };
  }, [auctionId, request]);

  const refresh = useCallback(() => refreshNow.current?.(), []);
  return { ...state, refresh };
}
