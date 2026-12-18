import {
  Building2,
  Factory,
  FlaskConical,
  Hammer,
  type LucideIcon,
  Plus,
  Warehouse,
  X,
  Zap,
} from "lucide-react";
import { useState } from "react";
import { Badge, Bar, Button, Card, cx, Select } from "../components/ui";
import { useI18n } from "../i18n";
import { formatDuration, useDescribe } from "./describe";
import type { Building, BuildOption, Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export const buildingIcons: Record<string, LucideIcon> = {
  office: Building2,
  warehouse: Warehouse,
  grid: Zap,
  fab: Factory,
  test_lab: FlaskConical,
};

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

function BuildingCard({ b, view, act }: { b: Building; view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const [grade, setGrade] = useState(b.setting || "commodity");
  const tickSeconds = view.round.tick_minutes * 60;
  const Icon = buildingIcons[b.kind] ?? Building2;
  const current = b.setting || "commodity";

  let status = <Badge>{t("dashboard.ready")}</Badge>;
  if (!b.ready) {
    status = <Badge tone="hot">{t("dashboard.building")}</Badge>;
  } else if (b.idle_reason) {
    status = <Badge tone="bad">{d.idle(b.idle_reason)}</Badge>;
  } else if (b.producer) {
    status = <Badge tone="good">{t("dashboard.running")}</Badge>;
  }

  let output: string | null = null;
  if (b.kind === "fab") output = t("dashboard.fabOutput", { n: number(b.output_per_day) });
  if (b.kind === "test_lab") {
    output = t("dashboard.labOutput", {
      wafers: number(b.output_per_day),
      chips: number(b.chips_per_day),
      grade: d.grade(current),
    });
  }

  return (
    <li
      className={cx(
        "flex flex-col gap-3 rounded-md border bg-paper/70 p-4",
        b.ready && b.idle_reason ? "border-bad/50" : "border-rule",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex items-center gap-3">
          <Icon className={cx("size-6", b.ready ? "text-accent" : "text-hot")} />
          <div className="space-y-1">
            <p className="font-semibold">{d.buildingName(b.id)}</p>
            <Levels level={b.level} max={view.rules.max_building_level} />
          </div>
        </div>
        {status}
      </div>
      {!b.ready && (
        <div className="space-y-1">
          <Bar value={b.build_ticks - b.ticks_left} max={b.build_ticks} tone="hot" />
          <p className="font-mono text-xs text-muted">
            {t("dashboard.readyIn", { time: formatDuration(b.ticks_left * tickSeconds) })}
          </p>
        </div>
      )}
      {output && <p className="text-sm text-muted">{output}</p>}
      <div className="mt-auto flex flex-wrap items-center gap-2">
        {b.kind === "test_lab" && b.ready && (
          <>
            <Select
              value={grade}
              onChange={(e) => setGrade(e.target.value)}
              aria-label={t("dashboard.switchTo")}
              className="w-auto py-1 text-sm"
            >
              {b.allowed_grades.map((g) => (
                <option key={g} value={g}>
                  {d.grade(g)}
                </option>
              ))}
            </Select>
            {grade !== current && (
              <Button
                size="sm"
                variant="secondary"
                onClick={() => act("configure", { building_id: b.id, grade })}
              >
                {t("dashboard.switchTo")}
              </Button>
            )}
          </>
        )}
        {b.ready && b.upgrade_cost !== null && (
          <Button
            size="sm"
            variant="ghost"
            disabled={b.upgrade_cost > view.company.capital}
            onClick={() => act("upgrade", { building_id: b.id })}
            title={t("dashboard.upgradeHint")}
          >
            <Hammer className="size-3.5" />
            {t("dashboard.upgrade", { level: b.level + 1, cost: credits(b.upgrade_cost) })}
          </Button>
        )}
      </div>
    </li>
  );
}

function OptionCard({ option, view, act }: { option: BuildOption; view: RoundView; act: Act }) {
  const { t, label, credits, number } = useI18n();
  const d = useDescribe();
  const [grade, setGrade] = useState("server");
  const grades = view.rules.grades.filter((g) => (view.rules.min_test_lab_level[g] ?? 1) <= 1);
  const Icon = buildingIcons[option.kind] ?? Building2;
  const facts = [t("dashboard.buildHours", { hours: option.build_hours })];
  if (option.power_kw) facts.push(`${number(option.power_kw)} kW`);
  if (option.engineers) facts.push(t("dashboard.engineersShort", { count: option.engineers }));

  return (
    <div className="flex flex-col gap-3 rounded-md border border-rule bg-paper/70 p-4 transition hover:border-accent/50">
      <div className="flex items-center gap-3">
        <Icon className="size-6 text-accent" />
        <div>
          <p className="font-semibold">{d.building(option.kind)}</p>
          <p className="font-mono text-sm text-accent">{credits(option.cost)}</p>
        </div>
      </div>
      <p className="text-sm">
        {label(`game.buildingInfo.${option.kind}`, "", {
          output: number(option.output_per_day),
          capacity: number(option.capacity),
        })}
      </p>
      <p className="font-mono text-xs text-muted">{facts.join(" · ")}</p>
      {option.kind === "test_lab" && (
        <Select
          value={grade}
          onChange={(e) => setGrade(e.target.value)}
          aria-label={t("dashboard.gradeForLab")}
          className="py-1 text-sm"
        >
          {grades.map((g) => (
            <option key={g} value={g}>
              {d.grade(g)}
            </option>
          ))}
        </Select>
      )}
      <Button
        className="mt-auto"
        variant="secondary"
        disabled={option.cost > view.company.capital}
        onClick={() =>
          act(
            "build",
            option.kind === "test_lab" ? { kind: option.kind, grade } : { kind: option.kind },
          )
        }
      >
        {t("dashboard.build")}
      </Button>
    </div>
  );
}

export function Buildings({ view, act }: { view: RoundView; act: Act }) {
  const { t } = useI18n();
  const [showBuild, setShowBuild] = useState(false);
  const busy = view.buildings.filter((b) => !b.ready).length;
  return (
    <>
      <Card
        title={t("dashboard.buildTitle")}
        icon={<Plus className="size-4" />}
        actions={
          <div className="flex items-center gap-3">
            <Badge tone={busy >= view.rules.max_constructions ? "warn" : "neutral"}>
              {t("dashboard.slots", { busy, max: view.rules.max_constructions })}
            </Badge>
            <Button
              size="sm"
              variant={showBuild ? "ghost" : "primary"}
              onClick={() => setShowBuild(!showBuild)}
              aria-expanded={showBuild}
            >
              {showBuild ? <X className="size-4" /> : <Plus className="size-4" />}
              {showBuild ? t("dashboard.close") : t("dashboard.openCatalog")}
            </Button>
          </div>
        }
      >
        {showBuild ? (
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
            {view.build_options.map((option) => (
              <OptionCard key={option.kind} option={option} view={view} act={act} />
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted">
            {t("dashboard.buildHint", { count: view.rules.max_constructions })}
          </p>
        )}
      </Card>
      <Card title={t("dashboard.buildingsTitle")} icon={<Factory className="size-4" />}>
        <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {view.buildings.map((b) => (
            <BuildingCard key={b.id} b={b} view={view} act={act} />
          ))}
        </ul>
      </Card>
    </>
  );
}
