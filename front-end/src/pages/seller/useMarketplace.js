import { useCallback, useEffect, useState } from "react";
import { useAuth } from "../../context/AuthContext";

export function useMarketplace() {
  const { refreshSession } = useAuth();

  return useCallback(async (path, { method = "GET", data, signal } = {}) => {
    const multipart = data instanceof FormData;
    const timeout = AbortSignal.timeout(12_000);
    let response;
    try {
      response = await fetch(path, {
        method,
        signal: signal ? AbortSignal.any([timeout, signal]) : timeout,
        headers: data && !multipart ? { Accept: "application/json", "Content-Type": "application/json" } : { Accept: "application/json" },
        body: multipart ? data : data === undefined ? undefined : JSON.stringify(data),
      });
    } catch {
      throw new Error("Marketplace is temporarily unavailable. Try again shortly.");
    }
    if (response.status === 401) await refreshSession();
    if (response.status === 204) return null;

    const payload = await response.json().catch(() => null);
    if (!response.ok || payload === null) {
      throw new Error(payload?.error?.message ?? "Marketplace is temporarily unavailable. Try again shortly.");
    }
    return payload;
  }, [refreshSession]);
}

export function useMarketplaceResource(path) {
  const request = useMarketplace();
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState(null);

  useEffect(() => {
    if (!path) return;
    const abort = new AbortController();
    request(path, { signal: abort.signal }).then(
      (data) => {
        if (!abort.signal.aborted) setResult({ path, attempt, data });
      },
      (error) => {
        if (!abort.signal.aborted) setResult({ path, attempt, error: error.message });
      },
    );
    return () => abort.abort();
  }, [path, attempt, request]);

  const current = result?.path === path && result.attempt === attempt ? result : null;
  return {
    data: current?.data,
    error: current?.error,
    loading: path !== null && !current,
    retry: () => setAttempt((count) => count + 1),
  };
}

export function editedFields(fields, saved) {
  return Object.fromEntries(Object.entries(fields).filter(([key, value]) => value !== saved[key]));
}
