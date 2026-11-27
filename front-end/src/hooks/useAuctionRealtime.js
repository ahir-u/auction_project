import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNotifications } from "../context/NotificationsContext";
import { useMarketplace } from "./useMarketplace";

const pollInterval = 4000;
const reconciliationInterval = 30_000;
const acknowledgementTimeout = 5000;
const invalidationDelay = 100;

export default function useAuctionRealtime(auctionId) {
  const request = useMarketplace();
  const { refresh: refreshNotifications } = useNotifications();
  const subscription = useMemo(() => ({ auctionId, request }), [auctionId, request]);
  const [state, setState] = useState(null);
  const [connection, setConnection] = useState(null);
  const refreshNow = useRef(null);

  useEffect(() => {
    const { auctionId, request } = subscription;
    const path = `/api/auctions/${encodeURIComponent(auctionId)}`;
    const controller = new AbortController();
    const { signal } = controller;
    let socket;
    let acknowledged = false;
    let attempts = 0;
    let reconnectTimer;
    let acknowledgementTimer;
    let pollTimer;
    let deadlineTimer;
    let invalidationTimer;
    let deadlineRefreshed;
    let pending = false;
    let refreshQueued = false;
    let terminal = false;
    let data;
    let receivedAt;

    function stopLiveUpdates() {
      clearTimeout(reconnectTimer);
      clearTimeout(acknowledgementTimer);
      clearTimeout(pollTimer);
      clearTimeout(deadlineTimer);
      clearTimeout(invalidationTimer);
      const previous = socket;
      socket = undefined;
      previous?.close();
    }

    function scheduleDeadline() {
      clearTimeout(deadlineTimer);
      if (data?.effective_status !== "active" || deadlineRefreshed === data.ends_at) return;
      const deadline = data.ends_at;
      const remaining = Date.parse(deadline) - Date.parse(data.server_time);
      if (remaining > 2_147_483_647) return;
      deadlineTimer = setTimeout(() => {
        deadlineRefreshed = deadline;
        void refresh();
      }, Math.max(50, remaining));
    }

    async function refresh(manual = false) {
      if (signal.aborted || (terminal && !manual)) return;
      clearTimeout(pollTimer);
      clearTimeout(invalidationTimer);
      invalidationTimer = undefined;
      if (pending) {
        refreshQueued = true;
        return;
      }

      pending = true;
      try {
        data = await request(path, { signal });
        if (signal.aborted) return;
        receivedAt = performance.now();
        if (data.status === "ended" || data.status === "cancelled") {
          terminal = true;
          stopLiveUpdates();
        } else {
          scheduleDeadline();
        }
        setState({ subscription, data, receivedAt });
      } catch (error) {
        if (signal.aborted) return;
        if (error.status === 404) {
          terminal = true;
          data = undefined;
          stopLiveUpdates();
        }
        setState({ subscription, data, receivedAt, error: error.message, status: error.status });
      } finally {
        pending = false;
        if (!signal.aborted && !terminal) {
          if (refreshQueued) {
            refreshQueued = false;
            void refresh();
          } else {
            pollTimer = setTimeout(refresh, acknowledged ? reconciliationInterval : pollInterval);
          }
        }
      }
    }

    function scheduleReconnect() {
      if (signal.aborted || terminal) return;
      setConnection({ subscription, status: attempts < 2 && navigator.onLine ? "reconnecting" : "polling" });
      const delay = Math.min(30_000, 1000 * 2 ** Math.min(attempts, 5) * (0.8 + Math.random() * 0.4));
      attempts++;
      reconnectTimer = setTimeout(connect, delay);
    }

    function connect() {
      if (signal.aborted || terminal || socket) return;
      if (typeof WebSocket !== "function") return;
      if (!navigator.onLine) {
        scheduleReconnect();
        return;
      }

      const url = new URL(`${path}/ws`, window.location.href);
      url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
      let connectionSocket;
      try {
        connectionSocket = new WebSocket(url);
      } catch {
        scheduleReconnect();
        return;
      }
      socket = connectionSocket;
      acknowledgementTimer = setTimeout(() => connectionSocket.close(), acknowledgementTimeout);

      connectionSocket.onmessage = ({ data: message }) => {
        if (socket !== connectionSocket || typeof message !== "string" || message.length > 1024) return;
        let event;
        try {
          event = JSON.parse(message);
        } catch {
          return;
        }
        if (event?.auction_id !== auctionId) return;
        if (event.type === "subscribed" && !acknowledged) {
          clearTimeout(acknowledgementTimer);
          acknowledged = true;
          attempts = 0;
          setConnection({ subscription, status: "live" });
          void refresh();
        } else if (event.type === "auction.changed" && acknowledged && !invalidationTimer) {
          invalidationTimer = setTimeout(() => {
            refreshNotifications();
            void refresh();
          }, invalidationDelay);
        }
      };

      connectionSocket.onclose = () => {
        if (socket !== connectionSocket) return;
        clearTimeout(acknowledgementTimer);
        socket = undefined;
        const wasAcknowledged = acknowledged;
        acknowledged = false;
        scheduleReconnect();
        if (wasAcknowledged) void refresh();
      };
    }

    function refreshVisible() {
      if (document.visibilityState === "visible") void refresh();
    }

    function refreshOnReturn() {
      void refresh();
    }

    refreshNow.current = () => refresh(true);
    void refresh();
    reconnectTimer = setTimeout(connect, 0);
    window.addEventListener("focus", refreshOnReturn);
    window.addEventListener("online", refreshOnReturn);
    document.addEventListener("visibilitychange", refreshVisible);
    return () => {
      controller.abort();
      stopLiveUpdates();
      refreshNow.current = null;
      window.removeEventListener("focus", refreshOnReturn);
      window.removeEventListener("online", refreshOnReturn);
      document.removeEventListener("visibilitychange", refreshVisible);
    };
  }, [subscription, refreshNotifications]);

  const refresh = useCallback(() => refreshNow.current?.(), []);
  return {
    ...(state?.subscription === subscription ? state : { loading: true }),
    connectionStatus: connection?.subscription === subscription ? connection.status : "polling",
    refresh,
  };
}
