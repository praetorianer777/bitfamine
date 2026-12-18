import { useEffect, useState } from "react";
import type { RoundView } from "./types";

/** Re-renders every second and returns the current time in milliseconds. */
export function useClock(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  return now;
}

/**
 * Tracks round time between polls. `fetchedAt` is when the view arrived; the
 * round clock only runs while the round does.
 */
export function useRoundClock(view: RoundView, fetchedAt: number) {
  const now = useClock();
  const elapsed = view.round.status === "running" ? Math.max(0, (now - fetchedAt) / 1000) : 0;
  const roundTime = view.round_time + elapsed;
  return {
    /** Seconds until the given second of round time. */
    left: (at: number) => Math.max(0, at - roundTime),
    /** The wall-clock time, in Unix seconds, of the given second of round time. */
    wall: (at: number) => view.now + (at - view.round_time),
  };
}
