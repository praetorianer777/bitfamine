import {
  ArrowRight,
  Boxes,
  CircuitBoard,
  Cpu,
  Factory,
  FlaskConical,
  History,
  Landmark,
  Lightbulb,
  Package,
  Zap,
} from "lucide-react";
import type { ReactNode } from "react";
import { Badge, Button, Card, cx, type Tone } from "../components/ui";
import { useI18n } from "../i18n";
import { useDescribe } from "./describe";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

function Delta({ value, children }: { value: number; children: ReactNode }) {
  return (
    <span
      className={cx(
        "rounded border px-2 py-1 font-mono text-sm",
        value > 0 ? "border-good/40 text-good" : "border-bad/40 text-bad",
      )}
    >
      {value > 0 ? "+" : ""}
      {children}
    </span>
  );
}

export function Since({
  since,
  view,
}: {
  since: NonNullable<RoundView["since"]>;
  view: RoundView;
}) {
  const { t, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const ticks = view.round.current_tick - since.from_tick;
  const e = since.events;
  const facts = [
    e.building_completed && t("dashboard.sinceCompleted", { count: e.building_completed }),
    e.order_filled && t("dashboard.sinceFills", { count: e.order_filled }),
    e.order_expired && t("dashboard.sinceExpired", { count: e.order_expired }),
    e.action_rejected && t("dashboard.sinceRejected", { count: e.action_rejected }),
    e.building_idle && t("dashboard.sinceIdle", { count: e.building_idle }),
  ].filter(Boolean);
  const items = Object.entries(since.inventory);

  return (
    <Card
      title={t("dashboard.sinceTitle")}
      icon={<History className="size-4" />}
      actions={<Badge tone="hot">{t("dashboard.sinceTicks", { count: ticks })}</Badge>}
      className="border-hot/30"
    >
      <div className="flex flex-wrap gap-2">
        {since.capital !== 0 && <Delta value={since.capital}>{credits(since.capital)}</Delta>}
        {items.map(([item, delta]) => (
          <Delta key={item} value={delta}>
            {number(delta)} {d.item(item)}
          </Delta>
        ))}
      </div>
      {facts.length > 0 && (
        <ul className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted">
          {facts.map((fact) => (
            <li key={String(fact)}>▸ {fact}</li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function Node({
  icon,
  title,
  value,
  sub,
  tone,
}: {
  icon: ReactNode;
  title: string;
  value: string;
  sub?: string;
  tone: Tone;
}) {
  return (
    <div
      className={cx(
        "flex min-w-0 flex-1 items-center gap-3 rounded-md border bg-paper/70 p-3 lg:flex-col lg:items-start lg:gap-1",
        tone === "bad" ? "border-bad/60 shadow-[0_0_14px_-4px_var(--color-bad)]" : "border-rule",
      )}
    >
      <span
        className={cx(
          "shrink-0",
          tone === "bad" ? "text-bad" : tone === "neutral" ? "text-muted" : "text-accent",
        )}
      >
        {icon}
      </span>
      <div className="min-w-0">
        <p className="truncate text-[0.62rem] uppercase tracking-widest text-muted">{title}</p>
        <p className="truncate font-mono text-base font-semibold text-ink">{value}</p>
        {sub && <p className="truncate text-xs text-muted">{sub}</p>}
      </div>
    </div>
  );
}

function Connector({ active, blocked }: { active: boolean; blocked: boolean }) {
  return (
    <div
      aria-hidden
      className={cx(
        "flex h-4 items-center lg:h-auto lg:w-8 lg:shrink-0",
        blocked ? "text-bad" : active ? "text-accent" : "text-rule",
      )}
    >
      <div className="mx-auto h-full w-0.5 bg-current lg:hidden" />
      <div className={cx("hidden h-0.5 flex-1 lg:block", active ? "flow-line" : "bg-current")} />
      <ArrowRight className="hidden size-3 shrink-0 lg:block" />
    </div>
  );
}

export function Flow({ view }: { view: RoundView }) {
  const { t, number } = useI18n();
  const d = useDescribe(view.buildings);
  const p = view.production;
  const blocked = (kind: string) =>
    view.buildings.some((b) => b.kind === kind && b.ready && b.idle_reason);
  const reasonOf = (kind: string) =>
    view.buildings.find((b) => b.kind === kind && b.ready && b.idle_reason)?.idle_reason;
  const stockOf = (prefix: string) =>
    view.market.filter((m) => m.item.startsWith(prefix)).reduce((s, m) => s + m.stock, 0);
  const chipStock = stockOf("chip:");
  const moduleStock = stockOf("module:");
  const modulesPerDay = Object.values(p.modules).reduce((s, n) => s + n, 0);
  const assembling = p.assembly_capacity > 0 || moduleStock > 0;
  const lineReason = reasonOf("assembly_line");
  const chipsPerDay = Object.values(p.chips).reduce((s, n) => s + n, 0);
  const wafers = view.company.inventory.wafer ?? 0;
  const perDay = (n: number) => t("dashboard.perDay", { n: number(n) });
  const fabReason = reasonOf("fab");
  const labReason = reasonOf("test_lab");

  return (
    <Card title={t("dashboard.flowTitle")} icon={<CircuitBoard className="size-4" />}>
      <div className="flex flex-col items-stretch lg:flex-row lg:items-center">
        <Node
          icon={<Zap className="size-5" />}
          title={t("dashboard.power")}
          value={`${number(view.load.power_needed)} kW`}
          sub={t("dashboard.flowOf", { n: number(view.load.power) })}
          tone={
            view.load.power_needed >= view.load.power && view.load.power > 0 ? "warn" : "accent"
          }
        />
        <Connector active={p.wafers > 0} blocked={fabReason === "no_power"} />
        <Node
          icon={<Factory className="size-5" />}
          title={t("dashboard.flowFabs")}
          value={p.wafer_capacity ? perDay(p.wafers) : t("dashboard.none")}
          sub={fabReason ? d.idle(fabReason) : t("dashboard.flowWafersUnit")}
          tone={blocked("fab") ? "bad" : p.wafer_capacity ? "accent" : "neutral"}
        />
        <Connector active={p.wafers > 0} blocked={fabReason === "storage_full"} />
        <Node
          icon={<Package className="size-5" />}
          title={t("dashboard.flowWafers")}
          value={number(wafers)}
          sub={`${number(view.load.stored)}/${number(view.load.storage)} ${t("dashboard.flowStored")}`}
          tone={view.load.stored >= view.load.storage ? "bad" : "accent"}
        />
        <Connector active={p.tested > 0} blocked={labReason === "no_wafers"} />
        <Node
          icon={<FlaskConical className="size-5" />}
          title={t("dashboard.flowLabs")}
          value={p.tested_capacity ? perDay(p.tested) : t("dashboard.none")}
          sub={labReason ? d.idle(labReason) : t("dashboard.flowWafersUnit")}
          tone={blocked("test_lab") ? "bad" : p.tested_capacity ? "accent" : "neutral"}
        />
        <Connector active={p.tested > 0} blocked={false} />
        <Node
          icon={<CircuitBoard className="size-5" />}
          title={t("dashboard.flowChips")}
          value={chipsPerDay ? perDay(chipsPerDay) : number(chipStock)}
          sub={t("dashboard.flowInStock", { n: number(chipStock) })}
          tone={chipsPerDay || chipStock ? "accent" : "neutral"}
        />
        {assembling && (
          <>
            <Connector active={modulesPerDay > 0} blocked={lineReason === "no_chips"} />
            <Node
              icon={<Cpu className="size-5" />}
              title={t("dashboard.flowLines")}
              value={p.assembly_capacity ? perDay(modulesPerDay) : t("dashboard.none")}
              sub={lineReason ? d.idle(lineReason) : t("dashboard.flowModulesUnit")}
              tone={blocked("assembly_line") ? "bad" : p.assembly_capacity ? "accent" : "neutral"}
            />
            <Connector active={modulesPerDay > 0} blocked={false} />
            <Node
              icon={<Boxes className="size-5" />}
              title={t("dashboard.flowModules")}
              value={number(moduleStock)}
              sub={t("dashboard.flowInStock", { n: number(moduleStock) })}
              tone={moduleStock || modulesPerDay ? "accent" : "neutral"}
            />
          </>
        )}
        <Connector active={chipStock > 0 || wafers > 0 || moduleStock > 0} blocked={false} />
        <Node
          icon={<Landmark className="size-5" />}
          title={t("dashboard.marketTitle")}
          value={number(view.orders.length)}
          sub={t("dashboard.flowOpenOrders")}
          tone="accent"
        />
      </div>
    </Card>
  );
}

type Hint = { key: string; tone: Tone; text: string; button?: ReactNode };

export function Hints({
  view,
  act,
  goMarket,
}: {
  view: RoundView;
  act: Act;
  goMarket: () => void;
}) {
  const { t, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const cost = (kind: string) => view.build_options.find((o) => o.kind === kind)?.cost ?? 0;
  const free = view.company.capital;
  const hints: Hint[] = [];
  const buildButton = (kind: string) => (
    <Button
      size="sm"
      disabled={cost(kind) > free}
      onClick={() => act("build", kind === "test_lab" ? { kind, grade: "server" } : { kind })}
    >
      {t("dashboard.doBuild", { kind: d.building(kind), cost: credits(cost(kind)) })}
    </Button>
  );

  if (view.company.capital < 0) {
    hints.push({ key: "overdrawn", tone: "bad", text: t("dashboard.hintOverdrawn") });
  } else if (view.costs.total > view.company.capital) {
    hints.push({
      key: "costs",
      tone: "bad",
      text: t("dashboard.hintCosts", { total: credits(view.costs.total) }),
    });
  }
  const has = (kind: string) => view.buildings.some((b) => b.kind === kind);
  if (!has("fab") && !has("test_lab") && !has("assembly_line")) {
    hints.push({
      key: "first",
      tone: "accent",
      text: t("dashboard.hintFirstFab"),
      button: buildButton("fab"),
    });
  }
  const reasons = new Set(
    view.buildings.filter((b) => b.ready).flatMap((b) => [b.idle_reason, b.short_of]),
  );
  if (reasons.has("no_power")) {
    hints.push({
      key: "power",
      tone: "bad",
      text: t("dashboard.hintNoPower"),
      button: buildButton("grid"),
    });
  }
  const staff = view.company.engineers + view.load.hiring;
  if (
    reasons.has("no_engineers") &&
    (view.load.hiring === 0 || view.load.engineers_needed > staff)
  ) {
    const missing = Math.max(1, view.load.engineers_needed - staff);
    const room = view.load.office - staff;
    hints.push({
      key: "engineers",
      tone: "bad",
      text: t("dashboard.hintNoEngineers"),
      button:
        room >= missing ? (
          <Button
            size="sm"
            disabled={missing * view.rules.hire_cost > free}
            onClick={() => act("hire", { count: missing })}
          >
            {t("dashboard.doHire", {
              count: missing,
              cost: credits(missing * view.rules.hire_cost),
            })}
          </Button>
        ) : (
          buildButton("office")
        ),
    });
  }
  if (reasons.has("no_wafers")) {
    const wafer = view.market.find((m) => m.item === "wafer");
    const amount = Math.max(1, view.production.tested_capacity);
    hints.push({
      key: "wafers",
      tone: "bad",
      text: t("dashboard.hintNoWafers"),
      button: wafer && (
        <Button
          size="sm"
          disabled={wafer.ask * amount > free}
          onClick={() =>
            act("place_order", { item: "wafer", side: "buy", price: wafer.ask, amount })
          }
        >
          {t("dashboard.doBuy", {
            amount: number(amount),
            item: d.item("wafer"),
            cost: credits(wafer.ask * amount),
          })}
        </Button>
      ),
    });
  }
  if (reasons.has("no_chips")) {
    hints.push({ key: "chips", tone: "bad", text: t("dashboard.hintNoChips") });
  }
  if (reasons.has("no_cash")) {
    hints.push({ key: "cash", tone: "bad", text: t("dashboard.hintNoCash") });
  }
  if (reasons.has("storage_full") || view.load.stored > view.load.storage * 0.85) {
    hints.push({
      key: "storage",
      tone: "warn",
      text: t("dashboard.hintStorage"),
      button: buildButton("warehouse"),
    });
  }
  const selling = new Set(view.orders.filter((o) => o.side === "sell").map((o) => o.item));
  const chips = view.market.filter(
    (m) => m.item !== "wafer" && m.stock > 0 && !selling.has(m.item),
  );
  if (chips.length > 0) {
    const value = chips.reduce((s, m) => s + m.stock * m.bid, 0);
    hints.push({
      key: "sell",
      tone: "good",
      text: t("dashboard.hintSellChips", { value: credits(value) }),
      button: (
        <Button size="sm" variant="hot" onClick={goMarket}>
          {t("dashboard.goMarket")}
        </Button>
      ),
    });
  }
  if (hints.length === 0) {
    hints.push({ key: "fine", tone: "good", text: t("dashboard.hintAllGood") });
  }

  const dot: Record<Tone, string> = {
    neutral: "bg-muted",
    good: "bg-good",
    warn: "bg-warn",
    bad: "bg-bad",
    accent: "bg-accent",
    hot: "bg-hot",
  };
  return (
    <Card title={t("dashboard.hintsTitle")} icon={<Lightbulb className="size-4" />}>
      <ul className="space-y-3">
        {hints.map((h) => (
          <li key={h.key} className="flex flex-wrap items-center justify-between gap-2">
            <span className="flex items-center gap-2 text-sm">
              <span
                className={cx(
                  "size-1.5 shrink-0 rounded-full shadow-[0_0_6px_currentColor]",
                  dot[h.tone],
                )}
              />
              {h.text}
            </span>
            {h.button}
          </li>
        ))}
      </ul>
    </Card>
  );
}
