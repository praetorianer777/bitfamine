import { Rocket } from "lucide-react";
import { Badge, Bar, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useRoundClock } from "./clock";
import { formatCountdown, formatDuration } from "./describe";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

/** The megaproject: stages that turn late money into points. */
export function Megaproject({
  view,
  act,
  fetchedAt,
}: {
  view: RoundView;
  act: Act;
  fetchedAt: number;
}) {
  const { t, credits, number } = useI18n();
  const clock = useRoundClock(view, fetchedAt);
  const m = view.megaproject;
  const running = m.ready_at !== undefined;
  const left = m.ready_at !== undefined ? clock.left(m.ready_at) : 0;
  const { round } = view;
  const roundLeft = ((round.total_ticks - round.current_tick) * 86_400) / round.ticks_per_day;
  const tooLate = !running && m.cost > 0 && m.seconds > roundLeft;
  return (
    <Card
      title={t("megaproject.title")}
      icon={<Rocket className="size-4" />}
      actions={
        <Badge tone={m.stage > 0 ? "good" : "neutral"}>
          {m.stage}/{m.stages}
        </Badge>
      }
    >
      <p className="text-xs text-muted">
        {t("megaproject.hint", {
          points: number(m.points),
          stages: number(m.stages),
          percent: number(m.partner_percent),
        })}
        {m.stage > 0 &&
          ` ${t("megaproject.partners", { percent: number(m.partner_percent * m.stage) })}`}
      </p>
      <div className="mt-3 space-y-2 text-sm">
        {running ? (
          <>
            <p>{t("megaproject.running", { stage: number(m.stage + 1) })}</p>
            <Bar value={m.seconds - left} max={m.seconds} tone="hot" />
            <p className="font-mono text-xs text-hot">
              {left > 0
                ? t("dashboard.readyIn", { time: formatCountdown(left) })
                : t("dashboard.finishing")}
            </p>
          </>
        ) : m.cost > 0 ? (
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              variant="secondary"
              disabled={view.company.capital < m.cost || tooLate}
              onClick={() => act("megaproject", {})}
            >
              {t("megaproject.start", { stage: number(m.stage + 1), cost: credits(m.cost) })}
            </Button>
            <span className="font-mono text-xs text-muted">{formatDuration(m.seconds)}</span>
            {tooLate && <span className="text-xs text-warn">{t("megaproject.tooLate")}</span>}
          </div>
        ) : (
          <p className="text-muted">{t("megaproject.complete")}</p>
        )}
      </div>
    </Card>
  );
}
