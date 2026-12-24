import { Rocket } from "lucide-react";
import { Badge, Bar, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useRoundClock } from "./clock";
import { formatCountdown, formatDuration, useDescribe } from "./describe";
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
  const d = useDescribe();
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
      <table className="mt-3 w-full text-xs">
        <thead className="text-left text-muted">
          <tr>
            <th className="font-normal">{t("megaproject.perDay")}</th>
            <th className="text-right font-normal">{t("megaproject.now")}</th>
            {m.next_partners && (
              <th className="text-right font-normal">
                {t("megaproject.withStage", { stage: number(m.stage + 1) })}
              </th>
            )}
          </tr>
        </thead>
        <tbody>
          {[...view.rules.items, "compute"].map((item) => (
            <tr key={item} className="border-t border-rule">
              <td className="py-0.5">{d.item(item)}</td>
              <td className="text-right font-mono">{number(m.partners[item] ?? 0)}</td>
              {m.next_partners && (
                <td className="text-right font-mono">{number(m.next_partners[item] ?? 0)}</td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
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
        ) : m.wanted ? (
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs text-warn">
              {t("megaproject.waiting", { stage: number(m.stage + 1), cost: credits(m.cost) })}
            </span>
            <Button size="sm" variant="ghost" onClick={() => act("cancel_megaproject", {})}>
              {t("megaproject.drop")}
            </Button>
          </div>
        ) : m.cost > 0 ? (
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              variant="secondary"
              disabled={tooLate}
              title={view.company.capital < m.cost ? t("megaproject.waitHint") : undefined}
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
