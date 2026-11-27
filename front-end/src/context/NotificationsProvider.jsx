import { useCallback, useEffect, useMemo } from "react";
import { useAuth } from "./AuthContext";
import { NotificationsContext } from "./NotificationsContext";
import { useNotificationResource } from "../hooks/useNotificationResource";

export default function NotificationsProvider({ children }) {
  const { status, user } = useAuth();
  const accountId = status === "authenticated" ? user.id : null;
  const refreshEvents = useMemo(() => accountId ? new EventTarget() : null, [accountId]);
  const refresh = useCallback(() => {
    if (!document.hidden) refreshEvents?.dispatchEvent(new Event("refresh"));
  }, [refreshEvents]);
  const { data } = useNotificationResource(accountId ? "/api/notifications/unread-count" : null, refreshEvents);

  useEffect(() => {
    if (!refreshEvents) return;
    let timer;
    function updatePolling() {
      clearInterval(timer);
      if (!document.hidden) {
        refresh();
        timer = setInterval(refresh, 10_000);
      }
    }
    if (!document.hidden) timer = setInterval(refresh, 10_000);
    window.addEventListener("focus", refresh);
    window.addEventListener("online", refresh);
    document.addEventListener("visibilitychange", updatePolling);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", refresh);
      window.removeEventListener("online", refresh);
      document.removeEventListener("visibilitychange", updatePolling);
    };
  }, [refreshEvents, refresh]);

  return (
    <NotificationsContext.Provider value={{ unreadCount: data?.unread_count, refresh, refreshEvents }}>
      {children}
    </NotificationsContext.Provider>
  );
}
