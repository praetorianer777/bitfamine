import {
  Building2,
  Construction,
  Cpu,
  Factory,
  FlaskConical,
  Hammer,
  type LucideIcon,
  Pause,
  Play,
  Plus,
  Server,
  Warehouse,
  X,
  Zap,
} from "lucide-react";
import { useState } from "react";
import { Badge, Bar, Button, Card, cx, Select } from "../components/ui";
import { useI18n } from "../i18n";
import { useRoundClock } from "./clock";
import { formatCountdown, formatDuration, useDescribe } from "./describe";
import type { Building, BuildOption, Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export const buildingIcons: Record<string, LucideIcon> = {
  office: Building2,
  warehouse: Warehouse,
  grid: Zap,
  fab: Factory,
  test_lab: FlaskConical,
  assembly_line: Cpu,
  data_hall: Server,
};

/** The setting a building runs on when none was chosen. */
function defaultSetting(kind: string): string {
  return kind === "assembly_line" ? "dimm" : "commodity";
}

function Levels({ level, max }: { level: number; max: number }) {
  return (
    <span className="flex gap-0.5" role="img" aria-label={`${level}/${max}`}>
      {Array.from({ length: max }, (_, i) => (
        <span
          // biome-ignore lint/suspicious/noArrayIndexKey: fixed positions, never reordered
          key={i}
          className={cx(
            "h-1.5 w-3 rounded-sm",
            i < level ? "bg-accent shadow-[0_0_6px_var(--color-accent)]" : "bg-rule",
          )}
        />
      ))}
    </span>
  );
}

/** Whether a new construction would wait in the build queue instead of starting now. */
function wouldQueue(view: RoundView, building?: Building): boolean {
  const busy = view.buildings.filter((b) => !b.ready).length;
  return (
    view.build_queue.length > 0 ||
    busy >= view.rules.max_constructions ||
    (building !== undefined && !building.ready)
  );
}

function queueFull(view: RoundView): boolean {
  return view.build_queue.length >= view.rules.max_queue;
}

/**
 * What one more level of the kind would leave the company short of once
 * everything under way and in the queue is built. A producer without enough
 * engineers or power stands idle as a whole.
 */
function shortfall(view: RoundView, kind: string): { engineers: number; power: number } {
  const levels = [
    ...view.buildings.map((b) => ({ kind: b.kind, levels: b.level })),
    ...view.build_queue.map((q) => ({ kind: q.kind, levels: 1 })),
  ];
  const added = view.build_options.find((o) => o.kind === kind);
  if (!added?.engineers && !added?.power_kw) return { engineers: 0, power: 0 };
  let engineers = added.engineers - view.company.engineers;
  let power = added.power_kw;
  for (const l of levels) {
    const spec = view.build_options.find((o) => o.kind === l.kind);
    if (!spec) continue;
    engineers += spec.engineers * l.levels;
    power += spec.power_kw * l.levels;
    if (l.kind === "grid") power -= spec.capacity * l.levels;
  }
  return { engineers: Math.max(0, engineers), power: Math.max(0, power) };
}

function Shortfall({ view, kind }: { view: RoundView; kind: string }) {
  const { t, number } = useI18n();
  const { engineers, power } = shortfall(view, kind);
  const missing = [
    engineers > 0 && t("dashboard.engineersShort", { count: engineers }),
    power > 0 && `${number(power)} kW`,
  ].filter(Boolean);
  if (missing.length === 0) return null;
  return (
    <p className="w-full text-xs text-hot">
      {t("dashboard.shortfall", { missing: missing.join(", ") })}
    </p>
  );
}

/** Shows when a second of round time is reached: to the second today, else with the date. */
function useFinishTime() {
  const { locale, dateTime } = useI18n();
  return (unixSeconds: number) => {
    const date = new Date(unixSeconds * 1000);
    return date.toDateString() === new Date().toDateString()
      ? date.toLocaleTimeString(locale)
      : dateTime(unixSeconds);
  };
}

function Timer({ b, view, fetchedAt }: { b: Building; view: RoundView; fetchedAt: number }) {
  const { t } = useI18n();
  const clock = useRoundClock(view, fetchedAt);
  const finish = useFinishTime();
  const left = clock.left(b.ready_at);
  return (
    <div className="space-y-1">
      <Bar value={b.build_seconds - left} max={b.build_seconds} tone="hot" />
      <p className="flex flex-wrap justify-between gap-x-3 font-mono text-xs text-muted">
        <span className="text-hot">
          {left > 0
            ? t("dashboard.readyIn", { time: formatCountdown(left) })
            : t("dashboard.finishing")}
        </span>
        <span>{t("dashboard.finishAt", { time: finish(clock.wall(b.ready_at)) })}</span>
      </p>
    </div>
  );
}

function CancelButton({ b, act }: { b: Building; act: Act }) {
  const { t, credits } = useI18n();
  const d = useDescribe();
  if (b.refund === null) return null;
  const refund = credits(b.refund);
  return (
    <Button
      size="sm"
      variant="danger"
      onClick={() => {
        if (
          window.confirm(t("dashboard.cancelConfirm", { building: d.building(b.kind), refund }))
        ) {
          void act("cancel_construction", { building_id: b.id });
        }
      }}
    >
      <X className="size-3.5" />
      {t("dashboard.cancelBuild", { refund })}
    </Button>
  );
}

function BuildingCard({
  b,
  view,
  act,
  fetchedAt,
}: {
  b: Building;
  view: RoundView;
  act: Act;
  fetchedAt: number;
}) {
  const { t, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const [setting, setSetting] = useState(b.next_setting || b.setting || defaultSetting(b.kind));
  const Icon = buildingIcons[b.kind] ?? Building2;
  const current = b.setting || defaultSetting(b.kind);
  const chosen = b.next_setting || current;
  const settingName = (s: string) =>
    b.kind === "assembly_line" ? d.item(`module:${s}`) : d.grade(s);
  const choices = b.kind === "assembly_line" ? b.allowed_products : b.allowed_grades;
  const field = b.kind === "assembly_line" ? "product" : "grade";

  let status = <Badge>{t("dashboard.ready")}</Badge>;
  if (!b.ready) {
    status = <Badge tone="hot">{t("dashboard.building")}</Badge>;
  } else if (b.paused) {
    status = <Badge tone="warn">{d.idle("paused")}</Badge>;
  } else if (b.idle_reason) {
    status = <Badge tone="bad">{d.idle(b.idle_reason)}</Badge>;
  } else if (b.short_of) {
    status = (
      <Badge tone="warn">
        {t("dashboard.runningPart", {
          percent: number(Math.floor((b.share ?? 0) / 10)),
        })}
      </Badge>
    );
  } else if (b.producer) {
    status = <Badge tone="good">{t("dashboard.running")}</Badge>;
  }

  let output: string | null = null;
  if (b.kind === "fab") {
    output = t(b.node ? "dashboard.fabOutputNode" : "dashboard.fabOutput", {
      n: number(b.output_per_day),
    });
  }
  if (b.kind === "test_lab") {
    output = t("dashboard.labOutput", {
      wafers: number(b.output_per_day),
      chips: number(b.chips_per_day),
      grade: d.grade(current),
    });
  }
  if (b.kind === "assembly_line") {
    const recipe = view.rules.recipes[current];
    output = t("dashboard.lineOutput", {
      chips: number(Math.ceil((b.output_per_day * (recipe?.chip_milli ?? 0)) / 1000)),
      chip: d.item(recipe?.chip ?? ""),
      n: number(b.output_per_day),
      product: d.item(`module:${current}`),
    });
  }

  if (b.kind === "data_hall") {
    output = t("dashboard.hallOutput", {
      installed: number(Object.values(b.installed ?? {}).reduce((a, n) => a + n, 0)),
      slots: number(b.slots),
      compute: number(b.compute_per_day),
    });
  }

  const planned = view.build_queue.filter((q) => q.building_id === b.id).length;
  const nextLevel = b.level + 1 + planned;
  const upgradeCost = b.upgrade_cost;
  const queues =
    wouldQueue(view, b) || (upgradeCost !== null && upgradeCost > view.company.capital);

  return (
    <li
      className={cx(
        "flex min-w-0 flex-col gap-3 rounded-md border bg-paper/70 p-4",
        b.ready && b.idle_reason && !b.paused ? "border-bad/50" : "border-rule",
      )}
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="flex items-center gap-3">
          <Icon className={cx("size-6", b.ready ? "text-accent" : "text-hot")} />
          <div className="space-y-1">
            <p className="font-semibold">{d.buildingName(b.id)}</p>
            <Levels level={b.level} max={view.rules.max_building_level} />
          </div>
        </div>
        {status}
      </div>
      {!b.ready && <Timer b={b} view={view} fetchedAt={fetchedAt} />}
      {output && <p className="text-sm text-muted">{output}</p>}
      {b.short_of && !b.paused && <p className="text-xs text-warn">{d.idle(b.short_of)}</p>}
      {b.next_setting && (
        <p className="text-xs text-accent">
          {t("dashboard.nextSetting", { setting: settingName(b.next_setting) })}
        </p>
      )}
      {b.kind === "data_hall" && <ComputeOutlook view={view} />}
      {b.kind === "data_hall" && <UnsoldCompute view={view} />}
      <div className="mt-auto flex flex-wrap items-center gap-2">
        {(b.kind === "test_lab" || b.kind === "assembly_line") && (
          <>
            <Select
              value={setting}
              onChange={(e) => setSetting(e.target.value)}
              aria-label={t("dashboard.switchTo")}
              className="w-auto py-1 text-sm"
            >
              {choices.map((g) => (
                <option key={g} value={g}>
                  {settingName(g)}
                </option>
              ))}
            </Select>
            {setting !== chosen && (
              <Button
                size="sm"
                variant="secondary"
                onClick={() => act("configure", { building_id: b.id, [field]: setting })}
              >
                {t("dashboard.switchTo")}
              </Button>
            )}
          </>
        )}
        {b.producer && b.ready && (
          <Button
            size="sm"
            variant="ghost"
            title={t("dashboard.pauseHint")}
            onClick={() => act(b.paused ? "resume" : "pause", { building_id: b.id })}
          >
            {b.paused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />}
            {t(b.paused ? "dashboard.resume" : "dashboard.pause")}
          </Button>
        )}
        {b.producer && b.ready && (
          <Select
            value={String(b.limit ?? 100)}
            onChange={(e) =>
              act("limit_output", { building_id: b.id, percent: Number(e.target.value) })
            }
            aria-label={t("dashboard.limit")}
            title={t("dashboard.limitHint")}
            className="w-auto py-1 text-sm"
          >
            {[...new Set([100, 75, 50, 25, b.limit ?? 100])].map((p) => (
              <option key={p} value={p}>
                {t("dashboard.limitTo", { percent: p })}
              </option>
            ))}
          </Select>
        )}
        {b.kind === "data_hall" && <InstallForm b={b} view={view} act={act} />}
        {b.kind === "fab" && b.ready && b.node_cost > 0 && b.idle_reason !== "retooling" && (
          <Button
            size="sm"
            variant="ghost"
            disabled={b.node_cost > view.company.capital}
            title={t("dashboard.nodeHint")}
            onClick={() =>
              window.confirm(t("dashboard.nodeConfirm", { cost: credits(b.node_cost) })) &&
              act("upgrade_node", { building_id: b.id })
            }
          >
            {t("dashboard.nodeUpgrade", { cost: credits(b.node_cost) })}
          </Button>
        )}
        {upgradeCost !== null && nextLevel <= view.rules.max_building_level && (
          <Button
            size="sm"
            variant="ghost"
            disabled={queues && queueFull(view)}
            onClick={() => act("upgrade", { building_id: b.id })}
            title={t(queues ? "dashboard.queueHint" : "dashboard.upgradeHint")}
          >
            <Hammer className="size-3.5" />
            {t(queues ? "dashboard.upgradeQueued" : "dashboard.upgrade", {
              level: nextLevel,
              cost: credits(upgradeCost),
            })}
          </Button>
        )}
        {upgradeCost !== null && nextLevel <= view.rules.max_building_level && (
          <Shortfall view={view} kind={b.kind} />
        )}
        {!b.ready && <CancelButton b={b} act={act} />}
      </div>
    </li>
  );
}

/** Warns before midnight that the world will not take all of today's compute. */
export function UnsoldCompute({ view }: { view: RoundView }) {
  const { t, number } = useI18n();
  const { compute_offered: offered, compute_sold: sold } = view.production;
  if (offered <= sold) return null;
  return (
    <p className="text-xs text-warn">
      {t("dashboard.computeUnsold", { offered: number(offered), lost: number(offered - sold) })}
    </p>
  );
}

function ComputeOutlook({ view }: { view: RoundView }) {
  const { t, credits, number } = useI18n();
  const p = view.production;
  return (
    <p className="text-xs text-muted">
      {t("dashboard.computeOutlook", {
        bid: credits(p.compute_bid),
        hours: number(view.rules.outlook_hours),
        likely: credits(p.compute_outlook),
        low: credits(p.compute_low),
        high: credits(p.compute_high),
      })}
    </p>
  );
}

function InstallForm({ b, view, act }: { b: Building; view: RoundView; act: Act }) {
  const { t, number } = useI18n();
  const d = useDescribe();
  const modules = view.rules.hall_modules;
  const held = (m: string) => view.company.inventory[m] ?? 0;
  const [item, setItem] = useState(modules.find((m) => held(m) > 0) ?? modules[0] ?? "");
  const total = (of?: Record<string, number>) => Object.values(of ?? {}).reduce((a, n) => a + n, 0);
  const waiting = total(b.to_install);
  const free = Math.max(0, b.slots - total(b.installed) - waiting);
  const room = b.slots - waiting;
  const [wanted, setWanted] = useState("");
  const amount = Math.min(
    room,
    Number.parseInt(wanted, 10) ||
      (free > 0 ? Math.min(held(item), free) || free : held(item) || 1),
  );
  return (
    <>
      {waiting > 0 && (
        <span className="flex flex-wrap items-center gap-2 text-xs text-warn">
          {t("dashboard.installWaits", { n: number(waiting) })}
          <Button
            size="sm"
            variant="ghost"
            onClick={() => act("cancel_install", { building_id: b.id })}
          >
            {t("dashboard.dropHiring")}
          </Button>
        </span>
      )}
      {room > 0 && (
        <>
          <Select
            value={item}
            onChange={(e) => setItem(e.target.value)}
            aria-label={t("dashboard.installWhat")}
            className="w-auto py-1 text-sm"
          >
            {modules.map((m) => (
              <option key={m} value={m}>
                {d.item(m)} ({number(held(m))})
              </option>
            ))}
          </Select>
          <input
            type="number"
            min={1}
            max={room}
            value={wanted}
            placeholder={number(amount)}
            onChange={(e) => setWanted(e.target.value)}
            aria-label={t("dashboard.count")}
            className="w-20 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
          />
          <Button
            size="sm"
            variant="secondary"
            title={t(free > 0 ? "dashboard.installHint" : "dashboard.installSpareHint")}
            disabled={amount < 1}
            onClick={() => act("install", { building_id: b.id, item, amount })}
          >
            {t(free > 0 ? "dashboard.install" : "dashboard.installSpare", { n: number(amount) })}
          </Button>
        </>
      )}
    </>
  );
}

function OptionCard({ option, view, act }: { option: BuildOption; view: RoundView; act: Act }) {
  const { t, label, credits, number } = useI18n();
  const d = useDescribe();
  const [grade, setGrade] = useState("server");
  const [product, setProduct] = useState("dimm");
  const grades = view.rules.grades;
  const products = view.rules.products;
  const withLevel = (name: string, level = 1) =>
    level > 1 ? t("dashboard.fromLevel", { name, level }) : name;
  const Icon = buildingIcons[option.kind] ?? Building2;
  const facts = [formatDuration(option.build_seconds)];
  if (option.power_kw) facts.push(`${number(option.power_kw)} kW`);
  if (option.engineers) facts.push(t("dashboard.engineersShort", { count: option.engineers }));
  const offCore = { percent: number(view.rules.off_core_percent) };
  const queues = wouldQueue(view) || option.cost > view.company.capital;
  const computeMarket = t("dashboard.computeMarket", {
    demand: number(view.production.compute_demand),
    supply: number(view.production.compute_supply),
  });

  return (
    <div className="flex flex-col gap-3 rounded-md border border-rule bg-paper/70 p-4 transition hover:border-accent/50">
      <div className="flex items-center gap-3">
        <Icon className="size-6 text-accent" />
        <div>
          <p className="font-semibold">{d.building(option.kind)}</p>
          <p className="font-mono text-sm text-accent">
            {credits(option.cost)}
            {option.off_core && (
              <span className="ml-2 text-xs text-muted" title={t("dashboard.offCoreHint", offCore)}>
                {t("dashboard.offCore", offCore)}
              </span>
            )}
          </p>
        </div>
      </div>
      <p className="text-sm">
        {label(`game.buildingInfo.${option.kind}`, "", {
          output: number(option.output_per_day),
          capacity: number(option.capacity),
          wear: number(view.rules.wear_bps / 100),
        })}
        {option.kind === "data_hall" && ` ${computeMarket}`}
      </p>
      <p className="font-mono text-xs text-muted">{facts.join(" · ")}</p>
      <Shortfall view={view} kind={option.kind} />
      {option.kind === "test_lab" && (
        <Select
          value={grade}
          onChange={(e) => setGrade(e.target.value)}
          aria-label={t("dashboard.gradeForLab")}
          className="py-1 text-sm"
        >
          {grades.map((g) => (
            <option key={g} value={g}>
              {withLevel(d.grade(g), view.rules.min_test_lab_level[g])}
            </option>
          ))}
        </Select>
      )}
      {option.kind === "assembly_line" && (
        <Select
          value={product}
          onChange={(e) => setProduct(e.target.value)}
          aria-label={t("dashboard.productForLine")}
          className="py-1 text-sm"
        >
          {products.map((p) => (
            <option key={p} value={p}>
              {withLevel(d.item(`module:${p}`), view.rules.recipes[p]?.min_level)}
            </option>
          ))}
        </Select>
      )}
      <Button
        className="mt-auto"
        variant="secondary"
        disabled={queues && queueFull(view)}
        title={queues ? t("dashboard.queueHint") : undefined}
        onClick={() =>
          act(
            "build",
            option.kind === "test_lab"
              ? { kind: option.kind, grade }
              : option.kind === "assembly_line"
                ? { kind: option.kind, product }
                : { kind: option.kind },
          )
        }
      >
        {queues ? t("dashboard.buildQueued") : t("dashboard.build")}
      </Button>
    </div>
  );
}

/** Running constructions with their countdowns, then the build queue. */
export function Constructions({
  view,
  act,
  fetchedAt,
}: {
  view: RoundView;
  act: Act;
  fetchedAt: number;
}) {
  const { t, credits } = useI18n();
  const d = useDescribe(view.buildings);
  const running = view.buildings.filter((b) => !b.ready).sort((a, z) => a.ready_at - z.ready_at);
  const busy = running.length;
  return (
    <Card
      title={t("dashboard.constructionsTitle")}
      icon={<Construction className="size-4" />}
      actions={
        <Badge tone={busy >= view.rules.max_constructions ? "warn" : "neutral"}>
          {t("dashboard.slots", { busy, max: view.rules.max_constructions })}
        </Badge>
      }
    >
      {running.length === 0 && view.build_queue.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.constructionsEmpty")}</p>
      ) : (
        <ol className="space-y-3 text-sm">
          {running.map((b) => (
            <li key={b.id} className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-semibold">
                  {d.buildingName(b.id)} · {t("dashboard.level", { level: b.level })}
                </span>
                <CancelButton b={b} act={act} />
              </div>
              <Timer b={b} view={view} fetchedAt={fetchedAt} />
            </li>
          ))}
          {view.build_queue.map((q, i) => (
            <li
              key={q.id}
              className="flex flex-wrap items-center justify-between gap-2 border-t border-rule pt-2"
            >
              <span className="space-y-0.5">
                <span className="block">
                  <span className="font-mono text-xs text-muted">{i + 1}. </span>
                  {q.building_id ? d.buildingName(q.building_id) : d.building(q.kind)} ·{" "}
                  {t("dashboard.level", { level: q.level })}
                </span>
                <span className="block font-mono text-xs text-muted">
                  {credits(q.cost)} · {formatDuration(q.build_seconds)}
                </span>
                {q.waiting && (
                  <span className="block text-xs text-warn">
                    {t("dashboard.queueWaiting", { reason: d.reason(q.waiting) })}
                  </span>
                )}
              </span>
              <span className="flex flex-wrap gap-1">
                {!q.building_id && !q.after && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={
                      view.build_queue.length >= view.rules.max_queue ||
                      view.build_queue.filter((o) => o.after === q.id).length + 1 >=
                        view.rules.max_building_level
                    }
                    onClick={() => act("upgrade", { queue_id: q.id })}
                  >
                    <Hammer className="size-3.5" />
                    {t("dashboard.queueLevel")}
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => act("cancel_queued", { queue_id: q.id })}
                >
                  <X className="size-3.5" />
                  {t("dashboard.unqueue")}
                </Button>
              </span>
            </li>
          ))}
        </ol>
      )}
      <p className="mt-3 text-xs text-muted">
        {t("dashboard.buildHint", {
          count: view.rules.max_constructions,
          queue: view.rules.max_queue,
          refund: view.rules.refund_percent,
        })}
      </p>
    </Card>
  );
}

export function Buildings({
  view,
  act,
  fetchedAt,
}: {
  view: RoundView;
  act: Act;
  fetchedAt: number;
}) {
  const { t } = useI18n();
  const [showBuild, setShowBuild] = useState(false);
  return (
    <>
      <Constructions view={view} act={act} fetchedAt={fetchedAt} />
      <Card
        title={t("dashboard.buildTitle")}
        icon={<Plus className="size-4" />}
        actions={
          <Button
            size="sm"
            variant={showBuild ? "ghost" : "primary"}
            onClick={() => setShowBuild(!showBuild)}
            aria-expanded={showBuild}
          >
            {showBuild ? <X className="size-4" /> : <Plus className="size-4" />}
            {showBuild ? t("dashboard.close") : t("dashboard.openCatalog")}
          </Button>
        }
      >
        {showBuild ? (
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
            {view.build_options.map((option) => (
              <OptionCard key={option.kind} option={option} view={view} act={act} />
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted">{t("dashboard.catalogHint")}</p>
        )}
      </Card>
      <Card title={t("dashboard.buildingsTitle")} icon={<Factory className="size-4" />}>
        <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {view.buildings.map((b) => (
            <BuildingCard key={b.id} b={b} view={view} act={act} fetchedAt={fetchedAt} />
          ))}
        </ul>
      </Card>
    </>
  );
}
