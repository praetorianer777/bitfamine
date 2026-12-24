import { Gavel } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useDescribe } from "./describe";
import type { Params, RoundView } from "./types";
import { useWhen } from "./when";

type Act = (kind: string, params: Params) => Promise<boolean>;
type Tender = RoundView["tenders"][number];

function Bid({ view, act, o }: { view: RoundView; act: Act; o: Tender }) {
  const { t, credits, number } = useI18n();
  const [price, setPrice] = useState(
    ((o.my_price ?? Math.min(o.bid, o.max_price)) / 100).toFixed(2),
  );
  const cents = Math.round(Number(price) * 100);
  const valid = cents > 0 && cents <= o.max_price;
  const points = Math.floor(o.points * Math.min(1, cents / o.reference));
  return (
    <>
      <p className="text-xs text-muted">
        {t("tender.terms", {
          max: credits(o.max_price),
          bid: credits(o.bid),
          deposit: credits(o.deposit),
        })}
      </p>
      <p className={`text-xs ${o.can_deliver < o.units ? "text-warn" : "text-good"}`}>
        {t("tender.canDeliver", { units: number(o.can_deliver) })}
      </p>
      {valid && (
        <p className="text-xs text-muted">
          {t("tender.pointsAt", {
            points: number(points),
            all: number(o.points),
            price: credits(o.reference),
          })}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <input
          type="number"
          min={0.01}
          max={o.max_price / 100}
          step={0.01}
          value={price}
          onChange={(e) => setPrice(e.target.value)}
          aria-label={t("tender.price")}
          className="w-28 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
        />
        <Button
          size="sm"
          variant="secondary"
          disabled={!valid || (!o.my_price && view.company.capital < o.deposit)}
          onClick={() => act("bid_tender", { tender_id: o.id, price: cents })}
        >
          {o.my_price ? t("tender.change") : t("tender.bidNow")}
        </Button>
        {o.my_price && (
          <>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => act("withdraw_bid", { tender_id: o.id })}
            >
              {t("tender.withdraw")}
            </Button>
            <span className="text-xs text-good">
              {t("tender.mine", { price: credits(o.my_price) })}
            </span>
          </>
        )}
      </div>
    </>
  );
}

function Row({ view, act, o }: { view: RoundView; act: Act; o: Tender }) {
  const { t, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const when = useWhen(view);
  const delivered = o.delivered ?? 0;
  const progress = {
    name: o.winner_name ?? "",
    price: credits(o.price ?? 0),
    delivered: number(delivered),
    units: number(o.units),
    due: when(o.due_tick),
  };
  return (
    <li className="space-y-2 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-semibold">
          {t("tender.order", { units: number(o.units), item: d.item(o.item) })}
        </span>
        <span className="flex flex-wrap gap-2">
          {o.open && <Badge>{t("tender.bidders", { count: number(o.bidders) })}</Badge>}
          {o.closed && o.winner_name && (
            <Badge tone={delivered >= o.units ? "good" : "bad"}>
              {delivered >= o.units ? t("tender.done") : t("tender.failed")}
            </Badge>
          )}
          <Badge tone="hot">
            {t(o.winner_name ? "tender.points" : "tender.upTo", {
              points: number(
                o.winner_name
                  ? Math.floor(o.points * Math.min(1, (o.price ?? 0) / o.reference))
                  : o.points,
              ),
            })}
          </Badge>
        </span>
      </div>
      {o.open ? (
        <>
          <p className="text-xs text-muted">
            {t("tender.until", { when: when(o.bids_until), due: when(o.due_tick) })}
          </p>
          <Bid key={o.my_price ?? 0} view={view} act={act} o={o} />
        </>
      ) : (
        <p className={o.mine ? "text-accent" : "text-muted"}>
          {o.mine
            ? t("tender.won", progress)
            : o.winner_name
              ? t("tender.awarded", progress)
              : t("tender.empty")}
        </p>
      )}
    </li>
  );
}

export function Tenders({ view, act }: { view: RoundView; act: Act }) {
  const { t, number } = useI18n();
  return (
    <Card title={t("tender.title")} icon={<Gavel className="size-4" />}>
      <p className="text-xs text-muted">
        {t("tender.hint", { reputation: number(view.rules.tender_failed_reputation) })}
      </p>
      {view.tenders.length === 0 ? (
        <p className="mt-2 text-sm text-muted">{t("tender.none")}</p>
      ) : (
        <ul className="divide-y divide-rule text-sm">
          {view.tenders.map((o) => (
            <Row key={o.id} view={view} act={act} o={o} />
          ))}
        </ul>
      )}
    </Card>
  );
}
