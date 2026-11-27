import { useCallback, useEffect, useState } from "react";
import { useAuth } from "../context/AuthContext";

export function useMarketplace() {
  const { refreshSession } = useAuth();

  return useCallback(async (path, { method = "GET", data, signal, headers } = {}) => {
    const multipart = data instanceof FormData;
    const timeout = AbortSignal.timeout(12_000);
    let response;
    try {
      response = await fetch(path, {
        method,
        signal: signal ? AbortSignal.any([timeout, signal]) : timeout,
        headers: {
          Accept: "application/json",
          ...(data !== undefined && !multipart ? { "Content-Type": "application/json" } : {}),
          ...headers,
        },
        body: multipart ? data : data === undefined ? undefined : JSON.stringify(data),
      });
    } catch {
      throw new Error("Marketplace is temporarily unavailable. Try again shortly.");
    }
    if (response.status === 401) await refreshSession();
    if (response.status === 204) return null;

    const payload = await response.json().catch(() => null);
    if (!response.ok || payload === null) {
      const error = new Error(payload?.error?.message ?? "Marketplace is temporarily unavailable. Try again shortly.");
      error.status = response.status;
      error.code = payload?.error?.code;
      throw error;
    }
    return payload;
  }, [refreshSession]);
}

export function useMarketplaceResource(path, revision = null) {
  const request = useMarketplace();
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState(null);
  const retry = useCallback(() => setAttempt((count) => count + 1), []);

  useEffect(() => {
    if (!path) return;
    const abort = new AbortController();
    request(path, { signal: abort.signal }).then(
      (data) => {
        if (!abort.signal.aborted) setResult({ path, revision, attempt, data, receivedAt: performance.now() });
      },
      (error) => {
        if (!abort.signal.aborted) setResult({ path, revision, attempt, error: error.message, status: error.status });
      },
    );
    return () => abort.abort();
  }, [path, revision, attempt, request]);

  const current = result?.path === path && result.revision === revision && result.attempt === attempt ? result : null;
  return {
    data: current?.data,
    error: current?.error,
    loading: path !== null && !current,
    receivedAt: current?.receivedAt,
    status: current?.status,
    retry,
  };
}

export function editedFields(fields, saved) {
  return Object.fromEntries(Object.entries(fields).filter(([key, value]) => value !== saved[key]));
}
