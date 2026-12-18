import { type FormEvent, useState } from "react";
import { Alert, Button, Card, cx, Field, Input, Select } from "../components/ui";
import { useI18n } from "../i18n";
import { parseCredits, useDescribe } from "./describe";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export function Market({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number, locale } = useI18n();
  const d = useDescribe();
  const [side, setSide] = useState<"buy" | "sell">("sell");
  const [item, setItem] = useState(view.rules.items[0] ?? "wafer");
  const [amount, setAmount] = useState("");
  const [price, setPrice] = useState("");
  const [invalid, setInvalid] = useState(false);

  const cents = parseCredits(price);
  const units = Number.parseInt(amount, 10);
  const total = cents !== null && units > 0 ? cents * units : null;

  function prefill(nextSide: "buy" | "sell", nextItem: string, quote: number) {
    setSide(nextSide);
    setItem(nextItem);
    setPrice(
      (quote / 100).toLocaleString(locale, { minimumFractionDigits: 2, useGrouping: false }),
    );
    setInvalid(false);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (cents === null || cents < 1 || !(units > 0)) {
      setInvalid(true);
      return;
    }
    setInvalid(false);
    if (await act("place_order", { side, item, amount: units, price: cents })) {
      setAmount("");
    }
  }

  return (
    <Card title={t("dashboard.marketTitle")}>
      <div className="-mx-5 overflow-x-auto px-5">
        <table className="w-full min-w-[34rem] text-sm">
          <thead className="text-left text-xs uppercase tracking-wide text-muted">
            <tr className="border-b border-rule">
              <th className="py-2 pr-3 font-medium">{t("dashboard.item")}</th>
              <th className="py-2 pr-3 text-right font-medium">{t("dashboard.stock")}</th>
              <th className="py-2 pr-3 text-right font-medium">{t("dashboard.worldBuys")}</th>
              <th className="py-2 pr-3 text-right font-medium">{t("dashboard.worldSells")}</th>
              <th className="py-2 pr-3 text-right font-medium">{t("dashboard.lastTrade")}</th>
              <th className="py-2" />
            </tr>
          </thead>
          <tbody className="font-mono tabular-nums">
            {view.market.map((row) => (
              <tr key={row.item} className="border-b border-rule/60 last:border-0">
                <td className="py-2 pr-3 font-sans font-medium">{d.item(row.item)}</td>
                <td className="py-2 pr-3 text-right">{number(row.stock)}</td>
                <td className="py-2 pr-3 text-right">{credits(row.bid)}</td>
                <td className="py-2 pr-3 text-right">{credits(row.ask)}</td>
                <td className="py-2 pr-3 text-right text-muted">{credits(row.last)}</td>
                <td className="py-2 text-right font-sans whitespace-nowrap">
                  <Button
                    variant="ghost"
                    disabled={row.stock === 0}
                    onClick={() => prefill("sell", row.item, row.bid)}
                  >
                    {t("dashboard.quickSell")}
                  </Button>
                  <Button variant="ghost" onClick={() => prefill("buy", row.item, row.ask)}>
                    {t("dashboard.quickBuy")}
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <form onSubmit={submit} className="mt-5 rounded-lg bg-paper p-3">
        <h3 className="mb-3 text-base font-semibold">{t("dashboard.placeTitle")}</h3>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Field label={t("dashboard.side")}>
            <div className="flex rounded-lg border border-rule p-0.5">
              {(["sell", "buy"] as const).map((option) => (
                <button
                  key={option}
                  type="button"
                  aria-pressed={side === option}
                  onClick={() => setSide(option)}
                  className={cx(
                    "flex-1 rounded-md px-3 py-1.5 text-sm font-semibold capitalize",
                    side === option
                      ? option === "buy"
                        ? "bg-good text-white"
                        : "bg-accent text-white"
                      : "text-muted",
                  )}
                >
                  {d.side(option)}
                </button>
              ))}
            </div>
          </Field>
          <Field label={t("dashboard.item")}>
            <Select value={item} onChange={(e) => setItem(e.target.value)}>
              {view.rules.items.map((i) => (
                <option key={i} value={i}>
                  {d.item(i)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t("dashboard.amount")}>
            <Input
              type="number"
              min={1}
              inputMode="numeric"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
              required
            />
          </Field>
          <Field label={t("dashboard.price")}>
            <Input
              inputMode="decimal"
              value={price}
              onChange={(e) => setPrice(e.target.value)}
              placeholder="4.75"
              required
            />
          </Field>
        </div>
        <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
          <span className="font-mono text-sm text-muted">
            {total !== null && t("dashboard.total", { total: credits(total) })}
          </span>
          <Button type="submit">{t("dashboard.place")}</Button>
        </div>
        {invalid && (
          <div className="mt-3">
            <Alert>{t("errors.invalid_price")}</Alert>
          </div>
        )}
        <p className="mt-3 text-xs text-muted">
          {t("dashboard.marketHint", {
            days: view.rules.order_lifetime_days,
            fee: number(view.rules.trade_fee_bps / 100),
          })}
        </p>
      </form>

      <h3 className="mt-5 mb-2 text-base font-semibold">{t("dashboard.ordersTitle")}</h3>
      {view.orders.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.ordersEmpty")}</p>
      ) : (
        <ul className="divide-y divide-rule/70 text-sm">
          {view.orders.map((o) => (
            <li key={o.id} className="flex items-center justify-between gap-3 py-2">
              <span>
                {t("dashboard.order", {
                  id: o.id,
                  side: d.side(o.side),
                  amount: number(o.amount),
                  item: d.item(o.item),
                  price: credits(o.price),
                })}
              </span>
              <Button variant="ghost" onClick={() => act("cancel_order", { order_id: o.id })}>
                {t("dashboard.cancel")}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
