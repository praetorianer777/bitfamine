import { Landmark } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import type { Params, RoundView } from "./types";
import { useWhen } from "./when";

type Act = (kind: string, params: Params) => Promise<boolean>;

/** The most to pay when the price moves before the order is carried out. */
const limit = (cost: number) => Math.max(1, Math.floor(cost * 1.1));

export function Shares({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const when = useWhen(view);
  const me = view.company.id;
  const { rules } = view;
  const names = new Map(view.shares.map((s) => [s.id, s.name]));
  const mine = view.shares.find((s) => s.id === me);
  const rivals = view.shares.filter((s) => s.id !== me);
  const [back, setBack] = useState(5);
  if (!mine) return null;
  const holders = Object.entries(mine.holders).sort((a, b) => b[1] - a[1]);
  const free = mine.costs.length;
  const backShares = Math.min(back, Math.max(1, free));
  const opensLater = view.round.current_tick < rules.shares_open_tick;
  const dayOf = (tick: number) => number(Math.floor(tick / view.round.ticks_per_day) + 1);
  return (
    <Card
      title={t("shares.title")}
      icon={<Landmark className="size-4" />}
      collapsible={holders.length === 0}
    >
      <p className="text-xs text-muted">
        {t("shares.hint", {
          control: number(rules.control_shares),
          max: number(rules.max_shares_per_day),
          notice: number(rules.notice_shares),
          days: number(rules.notice_days),
        })}
      </p>
      <div className="mt-2 space-y-1 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <span>{t("shares.mine", { own: number(mine.own), price: credits(mine.price) })}</span>
          {mine.parent && (
            <Badge tone="bad">
              {t("shares.subsidiaryOf", { name: names.get(mine.parent) ?? "?" })}
            </Badge>
          )}
        </div>
        {holders.length > 0 && (
          <>
            <ul className="text-xs text-muted">
              {holders.map(([id, n]) => (
                <li key={id}>
                  {t("shares.holder", { name: names.get(Number(id)) ?? "?", shares: number(n) })}
                  {(mine.free[id] ?? 0) < n && (
                    <span className="ml-2">
                      {t("shares.locked", {
                        shares: number(n - (mine.free[id] ?? 0)),
                        when: when(mine.unlocks[id] ?? 0),
                      })}
                    </span>
                  )}
                  {mine.notices[id] !== undefined && (
                    <span className="ml-2 text-bad">
                      {t("shares.noticeAgainst", { day: dayOf(mine.notices[id]) })}
                    </span>
                  )}
                </li>
              ))}
            </ul>
            <div className="flex flex-wrap items-center gap-2">
              <input
                type="number"
                min={1}
                max={Math.max(1, free)}
                value={back}
                onChange={(e) => setBack(Math.max(1, Number(e.target.value)))}
                aria-label={t("shares.count")}
                className="w-20 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
              />
              <Button
                size="sm"
                variant="secondary"
                disabled={free === 0}
                onClick={() =>
                  act("buy_back", {
                    shares: backShares,
                    max_cost: limit(mine.costs[backShares - 1] ?? 0),
                  })
                }
              >
                {t("shares.buyBack", { cost: credits(mine.costs[backShares - 1] ?? 0) })}
              </Button>
              {free > 0 && (
                <span className="text-xs text-muted">
                  {t("shares.counts", { value: credits(mine.counts?.[backShares - 1] ?? 0) })}
                </span>
              )}
            </div>
          </>
        )}
      </div>
      {rules.shares_closed && <p className="mt-3 text-xs text-warn">{t("shares.closed")}</p>}
      {opensLater && (
        <p className="mt-3 text-xs text-warn">
          {t("shares.opens", { day: dayOf(rules.shares_open_tick) })}
        </p>
      )}
      {!mine.parent && rivals.length > 0 && (
        <ul className="mt-3 divide-y divide-rule border-t border-rule text-sm">
          {rivals.map((r) => {
            const held = r.holders[me] ?? 0;
            const notice = r.notices[me];
            const left = Math.min(rules.max_shares_per_day - r.bought_today, r.own);
            return (
              <li key={r.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
                <span>
                  {r.name}
                  <span className="ml-2 text-xs text-muted">
                    {t("shares.rival", {
                      price: credits(r.price),
                      held: number(held),
                      own: number(r.own),
                    })}
                    {held > 0 && (
                      <span className={(r.stake ?? 0) >= (r.paid ?? 0) ? "text-good" : "text-bad"}>
                        {` · ${t("shares.stake", { value: credits(r.stake ?? 0), paid: credits(r.paid ?? 0) })}`}
                      </span>
                    )}
                  </span>
                  {r.parent === me && (
                    <span className="ml-2">
                      <Badge tone="good">{t("shares.yourSubsidiary")}</Badge>
                    </span>
                  )}
                </span>
                {notice !== undefined && (
                  <span className="text-xs text-muted">
                    {t("shares.noticeOwn", { day: dayOf(notice) })}
                  </span>
                )}
                <span className="flex flex-wrap gap-1">
                  {[1, 5, 10]
                    .filter(
                      (n) =>
                        n <= left && notice === undefined && !rules.shares_closed && !opensLater,
                    )
                    .map((n) => (
                      <Button
                        key={n}
                        size="sm"
                        variant="ghost"
                        disabled={view.company.capital < (r.costs[n - 1] ?? 0)}
                        onClick={() =>
                          act("buy_shares", {
                            target_id: r.id,
                            shares: n,
                            max_cost: limit(r.costs[n - 1] ?? 0),
                          })
                        }
                      >
                        <span>
                          +{n} · {credits(r.costs[n - 1] ?? 0)}
                          <span className="block text-[0.68rem] font-normal text-muted">
                            {t("shares.counts", { value: credits(r.counts?.[n - 1] ?? 0) })}
                          </span>
                        </span>
                      </Button>
                    ))}
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}
