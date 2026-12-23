import { FileSignature, Handshake, Inbox, Send } from "lucide-react";
import { type FormEvent, useState } from "react";
import { Badge, Bar, Button, Card, Field, Input, Select } from "../components/ui";
import { useI18n } from "../i18n";
import { parseCredits, useDescribe } from "./describe";
import type { Contract, Offer, Params, RoundView, Terms } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

type Draft = {
  to: number;
  side: "sell" | "buy";
  item: string;
  units: string;
  days: string;
  start: string;
  price: string;
  prepay: string;
  penalty: string;
  breach: string;
  exit: string;
  message: string;
  replyTo?: number;
};

const toCredits = (cents: number) => (cents / 100).toFixed(2);

function draftFrom(view: RoundView, to: number, side: "sell" | "buy", item: string): Draft {
  const row = view.market.find((m) => m.item === item);
  let price = row ? (side === "sell" ? row.ask : row.bid) : 100;
  if (item === "compute") price = view.production.compute_bid;
  return {
    to,
    side,
    item,
    units: "100",
    days: "5",
    start: "0",
    price: toCredits(price),
    prepay: "10",
    penalty: toCredits(Math.round(price / 4)),
    breach: "2",
    exit: toCredits(Math.round((100 * 5 * price) / 10)),
    message: "",
  };
}

function counterDraft(offer: Offer, me: number): Draft {
  const t = offer.terms;
  return {
    to: offer.from,
    side: t.seller === me ? "sell" : "buy",
    item: t.item,
    units: String(t.units_per_day),
    days: String(t.days),
    start: String(t.start_in_days),
    price: toCredits(t.price),
    prepay: String(t.prepay_bps / 100),
    penalty: toCredits(t.penalty_per_unit),
    breach: String(t.breach_after),
    exit: toCredits(t.exit_fee),
    message: "",
    replyTo: offer.id,
  };
}

function useNames(view: RoundView) {
  return (id: number) => view.companies.find((c) => c.id === id)?.name ?? `#${id}`;
}

function TermsList({ terms, view }: { terms: Terms; view: RoundView }) {
  const { t, credits, number } = useI18n();
  const d = useDescribe();
  const name = useNames(view);
  const total = terms.units_per_day * terms.days * terms.price;
  return (
    <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-sm sm:grid-cols-3">
      <Row label={t("contracts.seller")} value={name(terms.seller)} />
      <Row label={t("contracts.buyer")} value={name(terms.buyer)} />
      <Row label={t("contracts.item")} value={d.item(terms.item)} />
      <Row label={t("contracts.unitsPerDay")} value={number(terms.units_per_day)} />
      <Row label={t("contracts.days")} value={number(terms.days)} />
      <Row
        label={t("contracts.start")}
        value={t("contracts.startValue", { count: terms.start_in_days + 1 })}
      />
      <Row label={t("contracts.price")} value={credits(terms.price)} />
      <Row label={t("contracts.total")} value={credits(total)} />
      <Row
        label={t("contracts.prepay")}
        value={`${number(terms.prepay_bps / 100)} % (${credits((total * terms.prepay_bps) / 10_000)})`}
      />
      <Row label={t("contracts.penalty")} value={credits(terms.penalty_per_unit)} />
      <Row label={t("contracts.breach")} value={number(terms.breach_after)} />
      <Row label={t("contracts.exitFee")} value={credits(terms.exit_fee)} />
    </dl>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-[0.68rem] uppercase tracking-widest text-muted">{label}</dt>
      <dd className="truncate font-mono">{value}</dd>
    </div>
  );
}

function OfferForm({
  view,
  act,
  draft,
  setDraft,
}: {
  view: RoundView;
  act: Act;
  draft: Draft;
  setDraft: (d: Draft | null) => void;
}) {
  const { t, credits } = useI18n();
  const d = useDescribe();
  const rules = view.rules.contracts;
  const partners = view.companies.filter((c) => c.id !== view.company.id);
  const set = (patch: Partial<Draft>) => setDraft({ ...draft, ...patch });
  const ints = {
    units: Number.parseInt(draft.units, 10),
    days: Number.parseInt(draft.days, 10),
    start: Number.parseInt(draft.start, 10),
    prepay: Number.parseFloat(draft.prepay.replace(",", ".")),
    breach: Number.parseInt(draft.breach, 10),
  };
  const price = parseCredits(draft.price);
  const penalty = parseCredits(draft.penalty);
  const exit = parseCredits(draft.exit);
  const total =
    price !== null && ints.units > 0 && ints.days > 0 ? price * ints.units * ints.days : null;
  const valid =
    price !== null &&
    penalty !== null &&
    exit !== null &&
    ints.units >= 1 &&
    ints.days >= 1 &&
    ints.days <= rules.max_days &&
    ints.start >= 0 &&
    ints.start <= rules.max_start_in_days &&
    ints.prepay >= 0 &&
    ints.prepay * 100 <= rules.max_prepay_bps &&
    ints.breach >= 1 &&
    ints.breach <= ints.days;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!valid || price === null || penalty === null || exit === null) return;
    const params: Params = {
      to: draft.to,
      side: draft.side,
      item: draft.item,
      units_per_day: ints.units,
      days: ints.days,
      start_in_days: ints.start,
      price,
      prepay_bps: Math.round(ints.prepay * 100),
      penalty_per_unit: penalty,
      breach_after: ints.breach,
      exit_fee: exit,
    };
    if (draft.message.trim()) params.message = draft.message.trim();
    if (draft.replyTo !== undefined) params.reply_to = draft.replyTo;
    if (await act("offer_contract", params)) setDraft(null);
  }

  return (
    <Card
      title={draft.replyTo !== undefined ? t("contracts.counterTitle") : t("contracts.newTitle")}
      icon={<Send className="size-4" />}
    >
      <form onSubmit={submit} className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-3">
          <Field label={t("contracts.partner")}>
            <Select
              value={draft.to}
              disabled={draft.replyTo !== undefined}
              onChange={(e) => set({ to: Number(e.target.value) })}
            >
              {partners.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t("contracts.youWant")}>
            <Select
              value={draft.side}
              disabled={draft.replyTo !== undefined}
              onChange={(e) => set({ side: e.target.value as "sell" | "buy" })}
            >
              <option value="sell">{t("contracts.youSell")}</option>
              <option value="buy">{t("contracts.youBuy")}</option>
            </Select>
          </Field>
          <Field label={t("contracts.item")}>
            <Select
              value={draft.item}
              disabled={draft.replyTo !== undefined}
              onChange={(e) => set({ item: e.target.value })}
            >
              {view.rules.contract_items.map((item) => (
                <option key={item} value={item}>
                  {d.item(item)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t("contracts.unitsPerDay")}>
            <Input
              type="number"
              min={1}
              max={rules.max_units_per_day}
              value={draft.units}
              onChange={(e) => set({ units: e.target.value })}
            />
          </Field>
          <Field label={t("contracts.days")}>
            <Input
              type="number"
              min={1}
              max={rules.max_days}
              value={draft.days}
              onChange={(e) => set({ days: e.target.value })}
            />
          </Field>
          <Field label={t("contracts.startIn")} hint={t("contracts.startHint")}>
            <Input
              type="number"
              min={0}
              max={rules.max_start_in_days}
              value={draft.start}
              onChange={(e) => set({ start: e.target.value })}
            />
          </Field>
          <Field label={t("contracts.priceCr")}>
            <Input
              inputMode="decimal"
              value={draft.price}
              onChange={(e) => set({ price: e.target.value })}
            />
          </Field>
          <Field
            label={t("contracts.prepayPercent")}
            hint={t("contracts.prepayHint", { max: rules.max_prepay_bps / 100 })}
          >
            <Input
              inputMode="decimal"
              value={draft.prepay}
              onChange={(e) => set({ prepay: e.target.value })}
            />
          </Field>
          <Field label={t("contracts.penaltyCr")} hint={t("contracts.penaltyHint")}>
            <Input
              inputMode="decimal"
              value={draft.penalty}
              onChange={(e) => set({ penalty: e.target.value })}
            />
          </Field>
          <Field label={t("contracts.breach")} hint={t("contracts.breachHint")}>
            <Input
              type="number"
              min={1}
              value={draft.breach}
              onChange={(e) => set({ breach: e.target.value })}
            />
          </Field>
          <Field label={t("contracts.exitFeeCr")} hint={t("contracts.exitHint")}>
            <Input
              inputMode="decimal"
              value={draft.exit}
              onChange={(e) => set({ exit: e.target.value })}
            />
          </Field>
        </div>
        <Field label={t("contracts.message")} hint={t("contracts.messageHint")}>
          <Input
            value={draft.message}
            maxLength={rules.max_message}
            onChange={(e) => set({ message: e.target.value })}
          />
        </Field>
        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit" disabled={!valid}>
            {t("contracts.send")}
          </Button>
          <Button type="button" variant="ghost" onClick={() => setDraft(null)}>
            {t("contracts.discard")}
          </Button>
          {total !== null && (
            <span className="font-mono text-sm text-muted">
              {t("contracts.total")}: {credits(total)}
            </span>
          )}
        </div>
      </form>
    </Card>
  );
}

function Offers({
  view,
  act,
  counter,
}: {
  view: RoundView;
  act: Act;
  counter: (o: Offer) => void;
}) {
  const { t } = useI18n();
  const name = useNames(view);
  const me = view.company.id;
  const incoming = view.offers.filter((o) => o.to === me);
  const outgoing = view.offers.filter((o) => o.from === me);
  const rounds = view.rules.contracts.max_offer_rounds;
  return (
    <Card title={t("contracts.offersTitle")} icon={<Inbox className="size-4" />}>
      {view.offers.length === 0 && <p className="text-sm text-muted">{t("contracts.noOffers")}</p>}
      <ul className="divide-y divide-rule/60">
        {[...incoming, ...outgoing].map((o) => (
          <li key={o.id} className="space-y-3 py-3">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <Badge tone={o.to === me ? "hot" : "neutral"}>
                {o.to === me
                  ? t("contracts.from", { name: name(o.from) })
                  : t("contracts.to", { name: name(o.to) })}
              </Badge>
              {o.quest && <Badge tone="good">{t("contracts.quest")}</Badge>}
              <span className="text-muted">
                {t("contracts.round", { round: o.round, max: rounds })}
              </span>
            </div>
            {o.message && <p className="text-sm italic">„{o.message}“</p>}
            <TermsList terms={o.terms} view={view} />
            {o.blocked && (
              <p className="text-sm text-warn">
                {t(
                  o.blocked === "partner_cannot_prepay"
                    ? "contracts.cannotPrepay"
                    : (o.blocked === "no_contract_slot") === (o.to === me)
                      ? "contracts.youAreFull"
                      : "contracts.partnerIsFull",
                )}
              </p>
            )}
            <div className="flex flex-wrap gap-2">
              {o.to === me ? (
                <>
                  <Button
                    size="sm"
                    disabled={o.blocked !== undefined}
                    onClick={() => act("accept_offer", { offer_id: o.id })}
                  >
                    {t("contracts.accept")}
                  </Button>
                  {o.round < rounds && (
                    <Button size="sm" variant="secondary" onClick={() => counter(o)}>
                      {t("contracts.counter")}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="danger"
                    onClick={() => act("reject_offer", { offer_id: o.id })}
                  >
                    {t("contracts.reject")}
                  </Button>
                </>
              ) : (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => act("withdraw_offer", { offer_id: o.id })}
                >
                  {t("contracts.withdraw")}
                </Button>
              )}
            </div>
          </li>
        ))}
      </ul>
    </Card>
  );
}

const statusTone = {
  active: "accent",
  fulfilled: "good",
  broken: "bad",
  cancelled: "warn",
} as const;

function ContractList({ view, act }: { view: RoundView; act: Act }) {
  const { t, label, credits, number } = useI18n();
  const contracts = [...view.contracts].sort(
    (a, z) => Number(z.status === "active") - Number(a.status === "active") || z.id - a.id,
  );
  async function cancel(k: Contract) {
    if (!window.confirm(t("contracts.cancelConfirm", { fee: credits(k.terms.exit_fee) }))) return;
    await act("cancel_contract", { contract_id: k.id });
  }
  return (
    <Card
      title={t("contracts.contractsTitle")}
      icon={<FileSignature className="size-4" />}
      actions={
        <span className="text-xs text-muted">
          {t("contracts.slots", {
            used: view.contracts.filter((k) => k.status === "active").length,
            max: view.rules.contracts.slots,
          })}
        </span>
      }
    >
      {contracts.length === 0 && <p className="text-sm text-muted">{t("contracts.noContracts")}</p>}
      <ul className="divide-y divide-rule/60">
        {contracts.map((k) => (
          <li key={k.id} className="space-y-3 py-3">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <Badge tone={statusTone[k.status]}>{label(`contracts.status.${k.status}`)}</Badge>
              <span className="font-mono text-muted">
                {t("contracts.progress", {
                  done: k.deliveries,
                  days: k.terms.days,
                  delivered: number(k.delivered),
                  penalties: credits(k.penalties),
                })}
              </span>
              {k.shortfalls > 0 && k.status === "active" && (
                <Badge tone="warn">
                  {t("contracts.shortfalls", { n: k.shortfalls, max: k.terms.breach_after })}
                </Badge>
              )}
            </div>
            <Bar value={k.deliveries} max={k.terms.days} tone="accent" />
            <TermsList terms={k.terms} view={view} />
            {k.status === "active" && (
              <Button size="sm" variant="danger" onClick={() => cancel(k)}>
                {t("contracts.cancel")}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}

export function Contracts({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits } = useI18n();
  const [draft, setDraft] = useState<Draft | null>(null);
  const partner = view.companies.find((c) => c.id !== view.company.id);
  const start = () =>
    partner && setDraft(draftFrom(view, partner.id, "sell", view.rules.items[0] ?? "wafer"));
  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <div className="min-w-0 space-y-6 lg:col-span-2">
        {draft ? (
          <OfferForm view={view} act={act} draft={draft} setDraft={setDraft} />
        ) : (
          <Card title={t("contracts.title")} icon={<Handshake className="size-4" />}>
            <p className="mb-3 text-sm text-muted">{t("contracts.intro")}</p>
            <p className="mb-3 text-sm text-muted">
              {t("contracts.reputationHint", {
                value: credits(view.rules.contracts.reputation_value),
              })}
            </p>
            <Button onClick={start} disabled={!partner}>
              {t("contracts.newTitle")}
            </Button>
          </Card>
        )}
        <Offers view={view} act={act} counter={(o) => setDraft(counterDraft(o, view.company.id))} />
      </div>
      <div className="min-w-0 space-y-6">
        <ContractList view={view} act={act} />
      </div>
    </div>
  );
}
