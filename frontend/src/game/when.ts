import { useI18n } from "../i18n";
import type { RoundView } from "./types";

/** Formats a tick as the round's day and time. */
export function useWhen(view: RoundView) {
  const { t } = useI18n();
  const tpd = view.round.ticks_per_day;
  return (tick: number) => {
    const minutes = (tick % tpd) * view.round.tick_minutes;
    const time = `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
    return t("dashboard.logTime", { day: Math.floor(tick / tpd) + 1, time });
  };
}
