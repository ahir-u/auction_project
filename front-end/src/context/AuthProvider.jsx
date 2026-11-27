import { useCallback, useEffect, useRef, useState } from "react";
import { AuthContext } from "./AuthContext";

const unavailable = "Authentication is temporarily unavailable. Try again shortly.";

async function authRequest(action, { method = "GET", body, signal } = {}) {
  const timeout = AbortSignal.timeout(12_000);
  let response;
  try {
    response = await fetch(`/api/auth/${action}`, {
      method,
      signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
      headers: {
        Accept: "application/json",
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new Error(unavailable);
  }
  if (action === "logout" && response.status === 204) return null;

  const contentType = response.headers.get("Content-Type") || "";
  const payload = contentType.split(";")[0] === "application/json"
    ? await response.json().catch(() => null)
    : null;
  if (action === "me" && response.status === 401 && payload?.error?.code === "authentication_required") {
    return null;
  }
  if (!response.ok) {
    throw Object.assign(new Error(payload?.error?.message || unavailable), {
      code: payload?.error?.code,
      retryAfter: Number(response.headers.get("Retry-After")) || 0,
    });
  }
  if (action === "verify-email" && payload?.email_verified === true) return payload;
  if (action === "resend-verification" && payload?.verification_email_delivery === "sent" &&
      Number.isSafeInteger(payload.verification_retry_after_seconds)) return payload;
  if (typeof payload?.id !== "string") throw new Error(unavailable);
  return payload;
}

export default function AuthProvider({ children }) {
  const [session, setSession] = useState({ status: "loading", user: null });
  const pendingCheck = useRef(null);
  const mutatingSession = useRef(false);
  const sessionChanges = useRef(null);

  const checkSession = useCallback(() => {
    pendingCheck.current?.abort();
    const check = new AbortController();
    pendingCheck.current = check;
    return authRequest("me", { signal: check.signal })
      .then((user) => {
        if (!check.signal.aborted) {
          setSession({ status: user ? "authenticated" : "guest", user });
        }
      })
      .catch(() => {
        if (!check.signal.aborted) setSession({ status: "unavailable", user: null });
      })
      .finally(() => {
        if (pendingCheck.current === check) pendingCheck.current = null;
      });
  }, []);

  useEffect(() => {
    checkSession();
    return () => pendingCheck.current?.abort();
  }, [checkSession]);

  useEffect(() => {
    if (typeof BroadcastChannel !== "function") return;
    const channel = new BroadcastChannel("midas-auth-session");
    sessionChanges.current = channel;
    channel.onmessage = () => {
      setSession({ status: "loading", user: null });
      void checkSession();
    };
    return () => {
      sessionChanges.current = null;
      channel.close();
    };
  }, [checkSession]);

  function restoreSession() {
    setSession({ status: "loading", user: null });
    return checkSession();
  }

  async function updateSession(action, body) {
    if (mutatingSession.current) {
      throw new Error("Another authentication request is in progress. Try again shortly.");
    }
    mutatingSession.current = true;
    try {
      const user = await authRequest(action, { method: "POST", body });
      pendingCheck.current?.abort();
      setSession({
        status: user ? "authenticated" : "guest",
        user,
        verification: action === "register" && {
          delivery: user.verification_email_delivery,
          retryAt: Date.now() + (user.verification_retry_after_seconds ?? 0) * 1000,
        },
      });
      sessionChanges.current?.postMessage("changed");
    } finally {
      mutatingSession.current = false;
    }
  }

  return (
    <AuthContext.Provider value={{
      ...session,
      restoreSession,
      refreshSession: checkSession,
      verifyEmail: (token, signal) => authRequest("verify-email", { method: "POST", body: { token }, signal }),
      resendVerification: () => authRequest("resend-verification", { method: "POST" }),
      login: (body) => updateSession("login", body),
      register: (body) => updateSession("register", body),
      logout: () => updateSession("logout"),
    }}>
      {children}
    </AuthContext.Provider>
  );
}
