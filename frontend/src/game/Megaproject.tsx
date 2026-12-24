import { Rocket } from "lucide-react";
import { useState } from "react";
import { Badge, Bar, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useRoundClock } from "./clock";
import { formatCountdown, formatDuration, useDescribe } from "./describe";
import type { Params, RoundView } from "./types";

function Finale({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const cost = view.megaproject.part_cost ?? 0;
  const [value, setValue] = useState("");
  const amount = Math.min(cost, Math.round((Number.parseFloat(value) || 0) * 100));
  return (
    <div className="mt-3 space-y-2 border-t border-rule pt-3 text-sm">
      <p className="text-xs text-muted">
        {t("megaproject.finale", {
          cost: credits(cost),
          points: number(view.megaproject.part_points ?? 0),
        })}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <input
          type="number"
          min={1}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          aria-label={t("megaproject.finaleAmount")}
          placeholder={t("megaproject.finaleAmount")}
          className="w-36 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
        />
        <Button
          size="sm"
          variant="secondary"
          disabled={amount < 100}
          onClick={() => act("megaproject", { amount })}
        >
          {t("megaproject.finalePay", { cost: credits(amount) })}
        </Button>
      </div>
      {view.megaproject.pledged ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-warn">
            {t("megaproject.pledged", { cost: credits(view.megaproject.pledged) })}
          </span>
          <Button size="sm" variant="ghost" onClick={() => act("cancel_megaproject", {})}>
            {t("megaproject.drop")}
          </Button>
        </div>
      ) : null}
    </div>
  );
}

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
      {m.finale && <Finale view={view} act={act} />}
    </Card>
  );
}
