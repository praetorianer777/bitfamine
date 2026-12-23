import { Landmark } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export function Shares({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const me = view.company.id;
  const { rules } = view;
  const names = new Map(view.shares.map((s) => [s.id, s.name]));
  const mine = view.shares.find((s) => s.id === me);
  const rivals = view.shares.filter((s) => s.id !== me);
  const [back, setBack] = useState(5);
  if (!mine) return null;
  const holders = Object.entries(mine.holders).sort((a, b) => b[1] - a[1]);
  const backShares = Math.min(back, holders[0]?.[1] ?? 1);
  const backPrice =
    (Math.max(rules.min_share_price, (mine.value ?? 0) / (mine.own + backShares)) *
      (100 + rules.buy_back_premium)) /
    100;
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
                max={holders[0]?.[1] ?? 1}
                value={back}
                onChange={(e) => setBack(Math.max(1, Number(e.target.value)))}
                aria-label={t("shares.count")}
                className="w-20 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
              />
              <Button
                size="sm"
                variant="secondary"
                onClick={() => act("buy_back", { shares: backShares })}
              >
                {t("shares.buyBack", { cost: credits(backShares * backPrice) })}
              </Button>
            </div>
          </>
        )}
      </div>
      {!mine.parent && rivals.length > 0 && (
        <ul className="mt-3 divide-y divide-rule border-t border-rule text-sm">
          {rivals.map((r) => {
            const held = r.holders[me] ?? 0;
            const notice = r.notices[me];
            // The price is the value over the shares the company still owns, plus
            // the premium; the money raises the value again.
            const value = (r.price * 100 * r.own) / (100 + rules.share_premium);
            const stake = (value * held) / 100;
            const counts = ((value + r.price) * (held + 1)) / 100 - stake;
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
                    {r.own > 0 &&
                      ` · ${t("shares.counts", { percent: number(Math.round((100 * counts) / r.price)) })}`}
                    {held > 0 && (
                      <span
                        className={
                          r.paid === undefined || stake >= r.paid ? "text-good" : "text-muted"
                        }
                      >
                        {` · ${t("shares.stake", { value: credits(Math.round(stake)), paid: credits(r.paid ?? 0) })}`}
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
                <span className="flex gap-1">
                  {[1, 5, 10]
                    .filter((n) => n <= left && notice === undefined)
                    .map((n) => (
                      <Button
                        key={n}
                        size="sm"
                        variant="ghost"
                        disabled={view.company.capital < n * r.price}
                        onClick={() => act("buy_shares", { target_id: r.id, shares: n })}
                      >
                        +{n}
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
