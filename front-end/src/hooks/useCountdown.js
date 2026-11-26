import { useEffect, useState } from "react";

const pad = (n) => String(n).padStart(2, "0");

export function useCountdown(endsAt, serverTime, receivedAt, running) {
  const [now, setNow] = useState(() => performance.now());

  useEffect(() => {
    if (!running) return;
    const id = setInterval(() => setNow(performance.now()), 1000);
    return () => clearInterval(id);
  }, [running]);

  const remaining = Date.parse(endsAt) - Date.parse(serverTime) - Math.max(0, now - receivedAt);
  const totalSeconds = Math.max(0, Math.ceil(remaining / 1000));
  const d = Math.floor(totalSeconds / 86400);
  const h = Math.floor((totalSeconds % 86400) / 3600);
  const m = Math.floor((totalSeconds % 3600) / 60);
  const s = totalSeconds % 60;

  let label;
  if (d > 0) label = `${d}d ${h}h`;
  else if (h > 0) label = `${h}h ${pad(m)}m ${pad(s)}s`;
  else label = `${m}m ${pad(s)}s`;

  return { expired: remaining <= 0, label };
}
