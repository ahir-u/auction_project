import { useEffect, useState } from "react";

const pad = (n) => String(n).padStart(2, "0");

// Pass an end time (ms timestamp). Returns { ended, label } and updates every second.
export function useCountdown(endsAt) {
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);

  const totalSeconds = Math.max(0, Math.floor((endsAt - now) / 1000));
  const d = Math.floor(totalSeconds / 86400);
  const h = Math.floor((totalSeconds % 86400) / 3600);
  const m = Math.floor((totalSeconds % 3600) / 60);
  const s = totalSeconds % 60;

  let label;
  if (totalSeconds === 0) label = "Ended";
  else if (d > 0) label = `${d}d ${h}h`;
  else if (h > 0) label = `${h}h ${pad(m)}m ${pad(s)}s`;
  else label = `${m}m ${pad(s)}s`;

  return { ended: totalSeconds === 0, label };
}
