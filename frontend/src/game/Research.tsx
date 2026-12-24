import { Microscope } from "lucide-react";
import { Badge, Bar, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useRoundClock } from "./clock";
import { formatCountdown, formatDuration } from "./describe";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

const maxLevel = 5;

/** The research programs: one runs at a time, each level costs twice the last. */
export function Research({
  view,
  act,
  fetchedAt,
}: {
  view: RoundView;
  act: Act;
  fetchedAt: number;
}) {
  const { t, label, credits } = useI18n();
  const clock = useRoundClock(view, fetchedAt);
  const { tracks, project, waiting } = view.research;
  return (
    <Card title={t("research.title")} icon={<Microscope className="size-4" />}>
      <p className="text-xs text-muted">{t("research.hint")}</p>
      <ul className="mt-3 grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {tracks.map((r) => {
          const running = project?.track === r.track ? project : null;
          const left = running ? clock.left(running.ready_at) : 0;
          return (
            <li
              key={r.track}
              className="flex flex-col gap-2 rounded border border-rule p-3 text-sm"
            >
              <div className="flex items-start justify-between gap-2">
                <span className="font-semibold">
                  {label(`research.tracks.${r.track}.name`, r.track)}
                </span>
                <Badge tone={r.level > 0 ? "good" : "neutral"}>
                  {r.level}/{maxLevel}
                </Badge>
              </div>
              <p className="grow text-xs text-muted">
                {label(`research.tracks.${r.track}.effect`, "")}
              </p>
              {running ? (
                <div className="space-y-1">
                  <Bar
                    value={running.ready_at - running.started_at - left}
                    max={running.ready_at - running.started_at}
                    tone="hot"
                  />
                  <p className="font-mono text-xs text-hot">
                    {left > 0
                      ? t("dashboard.readyIn", { time: formatCountdown(left) })
                      : t("dashboard.finishing")}
                  </p>
                </div>
              ) : waiting === r.track ? (
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-xs text-warn">
                    {t("research.waiting", { cost: credits(r.cost) })}
                  </span>
                  <Button size="sm" variant="ghost" onClick={() => act("cancel_research", {})}>
                    {t("research.drop")}
                  </Button>
                </div>
              ) : r.cost > 0 ? (
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={project !== null}
                    title={view.company.capital < r.cost ? t("research.waitHint") : undefined}
                    onClick={() => act("research", { track: r.track })}
                  >
                    {t("research.start", { level: r.level + 1, cost: credits(r.cost) })}
                  </Button>
                  <span className="font-mono text-xs text-muted">{formatDuration(r.seconds)}</span>
                </div>
              ) : (
                <p className="text-xs text-muted">{t("research.complete")}</p>
              )}
            </li>
          );
        })}
      </ul>
    </Card>
  );
}
