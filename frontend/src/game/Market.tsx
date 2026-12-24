import { CircuitBoard, Disc3, Landmark, ListOrdered, SlidersHorizontal, X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { Alert, Badge, Button, Card, cx, Field, Input, Select } from "../components/ui";
import { useI18n } from "../i18n";
import { parseCredits, useDescribe } from "./describe";
import type { MarketRow, Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;
type Draft = { side: "buy" | "sell"; item: string; price: number } | null;

/** A line of the quoted prices at past midnights, with today's on the right. */
function Sparkline({ prices, label }: { prices: number[]; label: string }) {
  if (prices.length < 2) return null;
  const low = Math.min(...prices);
  const high = Math.max(...prices);
  const span = high - low || 1;
  const points = prices
    .map((p, i) => `${(i / (prices.length - 1)) * 100},${22 - ((p - low) / span) * 20}`)
    .join(" ");
  const rising = (prices.at(-1) ?? 0) >= (prices[0] ?? 0);
  return (
    <svg
      viewBox="0 0 100 24"
      preserveAspectRatio="none"
      className="h-8 w-full"
      role="img"
      aria-label={label}
    >
      <polyline
        points={points}
        fill="none"
        strokeWidth="1.5"
        vectorEffect="non-scaling-stroke"
        className={rising ? "stroke-good" : "stroke-bad"}
      />
    </svg>
  );
}

/** Where the price is heading, once that is more than a small move. */
function Outlook({ row, hours }: { row: MarketRow; hours: number }) {
  const { t, credits, number } = useI18n();
  const percent = Math.round(((row.outlook - row.bid) / row.bid) * 100);
  if (Math.abs(percent) < 5) return null;
  return (
    <p className={cx("font-mono text-xs", percent > 0 ? "text-good" : "text-bad")}>
      {t("dashboard.outlook", {
        hours: number(hours),
        price: credits(row.outlook),
        low: credits(row.outlook_low),
        high: credits(row.outlook_high),
        percent: `${percent > 0 ? "+" : ""}${number(percent)}`,
      })}
    </p>
  );
}

function ItemCard({
  row,
  view,
  act,
  edit,
}: {
  row: MarketRow;
  view: RoundView;
  act: Act;
  edit: (draft: Draft) => void;
}) {
  const { t, credits, number } = useI18n();
  const d = useDescribe();
  const Icon = row.item === "wafer" ? Disc3 : CircuitBoard;
  const selling = view.orders.some((o) => o.item === row.item && o.side === "sell");
  const standing = view.orders.find((o) => o.item === row.item && o.standing);
  const change = row.last !== null ? row.bid - row.last : 0;

  return (
    <div className="flex flex-col gap-3 rounded-md border border-rule bg-paper/70 p-4">
      <div className="flex items-start justify-between gap-2">
        <div className="flex items-center gap-2">
          <Icon className="size-5 text-accent" />
          <p className="font-semibold">{d.item(row.item)}</p>
        </div>
        <Badge tone={row.stock > 0 ? "accent" : "neutral"}>
          {t("dashboard.inStock", { n: number(row.stock) })}
        </Badge>
      </div>
      <dl className="grid grid-cols-2 gap-2 text-sm">
        <div>
          <dt className="text-[0.68rem] uppercase tracking-widest text-muted">
            {t("dashboard.youGet")}
          </dt>
          <dd className="font-mono text-lg font-semibold text-hot">{credits(row.bid)}</dd>
        </div>
        <div>
          <dt className="text-[0.68rem] uppercase tracking-widest text-muted">
            {t("dashboard.youPay")}
          </dt>
          <dd className="font-mono text-lg font-semibold text-accent">{credits(row.ask)}</dd>
        </div>
      </dl>
      <p className="font-mono text-xs text-muted">
        {t("dashboard.lastTrade")}: {credits(row.last)}
        {change !== 0 && (
          <span className={cx("ml-1", change > 0 ? "text-good" : "text-bad")}>
            {change > 0 ? "▲" : "▼"}
          </span>
        )}
      </p>
      <p className={cx("font-mono text-xs", row.wanted < row.stock ? "text-warn" : "text-muted")}>
        {t("dashboard.worldDemand", { demand: number(row.demand), wanted: number(row.wanted) })}
      </p>
      <Outlook row={row} hours={view.rules.outlook_hours} />
      {row.reserved > 0 && (
        <p className="font-mono text-xs text-muted">
          {t("dashboard.reserved", { n: number(row.reserved) })}
        </p>
      )}
      <Sparkline
        prices={row.history}
        label={t("dashboard.priceHistory", { days: number(row.history.length) })}
      />
      <div className="mt-auto flex flex-wrap gap-2">
        <Button
          size="sm"
          variant="hot"
          disabled={row.stock <= row.reserved}
          onClick={() =>
            act("place_order", {
              item: row.item,
              side: "sell",
              price: row.bid,
              amount: row.stock - row.reserved,
            })
          }
          title={selling ? t("dashboard.alreadySelling") : undefined}
        >
          {t("dashboard.sellAll")}
        </Button>
        <Button
          size="sm"
          variant={standing ? "hot" : "ghost"}
          aria-pressed={standing !== undefined}
          title={t("dashboard.standingHint")}
          onClick={() =>
            standing
              ? act("cancel_order", { order_id: standing.id })
              : act("place_order", { item: row.item, side: "sell", price: 1, standing: 1 })
          }
        >
          {t(standing ? "dashboard.standingOn" : "dashboard.standing")}
        </Button>
        <Button
          size="sm"
          variant="secondary"
          onClick={() => edit({ side: "buy", item: row.item, price: row.ask })}
        >
          {t("dashboard.quickBuy")}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          onClick={() => edit({ side: "sell", item: row.item, price: row.bid })}
          aria-label={t("dashboard.placeTitle")}
        >
          <SlidersHorizontal className="size-3.5" />
        </Button>
      </div>
    </div>
  );
}

function OrderForm({
  view,
  act,
  draft,
  close,
}: {
  view: RoundView;
  act: Act;
  draft: NonNullable<Draft>;
  close: () => void;
}) {
  const { t, credits, number, locale } = useI18n();
  const d = useDescribe();
  const [side, setSide] = useState(draft.side);
  const [item, setItem] = useState(draft.item);
  const [amount, setAmount] = useState("");
  const [price, setPrice] = useState(
    (draft.price / 100).toLocaleString(locale, { minimumFractionDigits: 2, useGrouping: false }),
  );
  const [invalid, setInvalid] = useState(false);

  const cents = parseCredits(price);
  const units = Number.parseInt(amount, 10);
  const total = cents !== null && units > 0 ? cents * units : null;
  const incoming = view.orders.reduce((sum, o) => sum + (o.side === "buy" ? o.amount : 0), 0);
  const room = Math.max(0, view.load.storage - view.load.stored - incoming);
  const affordable = cents ? Math.max(0, Math.floor(view.company.capital / cents)) : 0;
  const now = Math.min(room, affordable);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (cents === null || cents < 1 || !(units > 0)) {
      setInvalid(true);
      return;
    }
    setInvalid(false);
    if (await act("place_order", { side, item, amount: units, price: cents })) close();
  }

  return (
    <form
      onSubmit={submit}
      className="rounded-md border border-accent/40 bg-paper/80 p-4 shadow-glow"
    >
      <div className="mb-3 flex items-center justify-between">
        <h3 className="text-sm font-semibold uppercase tracking-widest text-accent">
          {t("dashboard.placeTitle")}
        </h3>
        <Button size="sm" variant="ghost" onClick={close} aria-label={t("dashboard.close")}>
          <X className="size-4" />
        </Button>
      </div>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Field label={t("dashboard.side")}>
          <div className="flex rounded-md border border-rule p-0.5">
            {(["sell", "buy"] as const).map((option) => (
              <button
                key={option}
                type="button"
                aria-pressed={side === option}
                onClick={() => setSide(option)}
                className={cx(
                  "flex-1 rounded px-3 py-1.5 text-sm font-semibold capitalize",
                  side === option
                    ? option === "buy"
                      ? "bg-accent text-paper"
                      : "bg-hot text-paper"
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
            autoFocus
          />
        </Field>
        <Field label={t("dashboard.price")}>
          <Input
            inputMode="decimal"
            value={price}
            onChange={(e) => setPrice(e.target.value)}
            required
          />
        </Field>
      </div>
      <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
        <span className="font-mono text-sm text-muted">
          {total !== null && t("dashboard.total", { total: credits(total) })}
        </span>
        <Button type="submit" variant={side === "sell" ? "hot" : "primary"}>
          {t("dashboard.place")}
        </Button>
      </div>
      {side === "buy" && total !== null && units > now && (
        <p className="mt-3 text-xs text-warn">
          {t(room <= affordable ? "dashboard.orderShortRoom" : "dashboard.orderShortMoney", {
            now: number(now),
            rest: number(units - now),
          })}
        </p>
      )}
      {side === "sell" && units > (view.company.inventory[item] ?? 0) && (
        <p className="mt-3 text-xs text-warn">
          {t("dashboard.orderShortGoods", { n: number(view.company.inventory[item] ?? 0) })}
        </p>
      )}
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
  );
}

export function Market({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const d = useDescribe();
  const [draft, setDraft] = useState<Draft>(null);

  return (
    <>
      <Card title={t("dashboard.marketTitle")} icon={<Landmark className="size-4" />}>
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          {view.market.map((row) => (
            <ItemCard key={row.item} row={row} view={view} act={act} edit={setDraft} />
          ))}
        </div>
        {draft && (
          <div className="mt-4">
            <OrderForm
              key={`${draft.side}-${draft.item}-${draft.price}`}
              view={view}
              act={act}
              draft={draft}
              close={() => setDraft(null)}
            />
          </div>
        )}
        <p className="mt-4 text-xs text-muted">{t("dashboard.marketExplain")}</p>
      </Card>

      <Card title={t("dashboard.ordersTitle")} icon={<ListOrdered className="size-4" />}>
        {view.orders.length === 0 ? (
          <p className="text-sm text-muted">{t("dashboard.ordersEmpty")}</p>
        ) : (
          <ul className="divide-y divide-rule text-sm">
            {view.orders.map((o) => (
              <li key={o.id} className="flex items-center justify-between gap-3 py-2">
                <span className="flex flex-wrap items-center gap-2">
                  <Badge tone={o.side === "sell" ? "hot" : "accent"}>{d.side(o.side)}</Badge>
                  <span className="font-mono">
                    {number(o.amount + (o.waiting ?? 0))} {d.item(o.item)} · {credits(o.price)}
                  </span>
                  {o.standing && (
                    <span className="text-xs text-muted">{t("dashboard.standingOrder")}</span>
                  )}
                  {o.waiting && (
                    <span className="text-xs text-warn">
                      {t("dashboard.orderWaiting", {
                        n: number(o.waiting),
                        reason: d.reason(o.waiting_for ?? ""),
                      })}
                    </span>
                  )}
                </span>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => act("cancel_order", { order_id: o.id })}
                >
                  {t("dashboard.cancel")}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  );
}
