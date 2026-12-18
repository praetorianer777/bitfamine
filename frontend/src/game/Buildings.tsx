import { useState } from "react";
import { Badge, Button, Card, Select } from "../components/ui";
import { useI18n } from "../i18n";
import { formatDuration, useDescribe } from "./describe";
import type { Building, BuildOption, Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

function BuildingRow({ b, view, act }: { b: Building; view: RoundView; act: Act }) {
  const { t, credits } = useI18n();
  const d = useDescribe();
  const [grade, setGrade] = useState(b.setting || "commodity");
  const tickSeconds = view.round.tick_minutes * 60;

  let status = <Badge>{t("dashboard.ready")}</Badge>;
  if (!b.ready) {
    status = (
      <Badge tone="accent">
        {t("dashboard.underConstruction", { time: formatDuration(b.ticks_left * tickSeconds) })}
      </Badge>
    );
  } else if (b.idle_reason) {
    status = <Badge tone="warn">{t("dashboard.idle", { reason: d.idle(b.idle_reason) })}</Badge>;
  } else if (b.producer) {
    status = <Badge tone="good">{t("dashboard.running")}</Badge>;
  }

  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
      <div className="min-w-40 flex-1">
        <p className="font-semibold">
          {d.building(b.kind)} <span className="font-normal text-muted">#{b.id}</span>
        </p>
        <p className="text-sm text-muted">
          {t("dashboard.level", { level: b.level })}
          {b.kind === "test_lab" && (
            <> · {t("dashboard.produces", { grade: d.grade(b.setting || "commodity") })}</>
          )}
        </p>
      </div>
      <div>{status}</div>
      <div className="flex flex-wrap items-center gap-2">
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
            <Button
              variant="secondary"
              disabled={grade === (b.setting || "commodity")}
              onClick={() => act("configure", { building_id: b.id, grade })}
            >
              {t("dashboard.switchTo")}
            </Button>
          </>
        )}
        {b.ready && b.upgrade_cost !== null && (
          <Button
            variant="secondary"
            disabled={b.upgrade_cost > view.company.capital}
            onClick={() => act("upgrade", { building_id: b.id })}
          >
            {t("dashboard.upgrade", { level: b.level + 1, cost: credits(b.upgrade_cost) })}
          </Button>
        )}
        {b.upgrade_cost === null && (
          <span className="text-xs text-muted">{t("dashboard.maxLevel")}</span>
        )}
      </div>
    </li>
  );
}

function OptionCard({ option, view, act }: { option: BuildOption; view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const d = useDescribe();
  const [grade, setGrade] = useState("commodity");
  const grades = view.rules.grades.filter((g) => (view.rules.min_test_lab_level[g] ?? 1) <= 1);
  const details = [t("dashboard.buildHours", { hours: option.build_hours })];
  if (option.power_kw) {
    details.push(
      t("dashboard.needs", { power: number(option.power_kw), engineers: option.engineers }),
    );
  }
  if (option.output_per_day) details.push(t("dashboard.output", { output: option.output_per_day }));
  if (option.capacity) details.push(t("dashboard.capacity", { capacity: number(option.capacity) }));

  return (
    <div className="flex flex-col justify-between gap-3 rounded-lg border border-rule p-3">
      <div>
        <p className="font-semibold">{d.building(option.kind)}</p>
        <p className="font-mono text-sm">{credits(option.cost)}</p>
        <p className="mt-1 text-xs text-muted">{details.join(" · ")}</p>
      </div>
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
  return (
    <Card
      title={t("dashboard.buildingsTitle")}
      actions={
        <Button variant="ghost" onClick={() => setShowBuild(!showBuild)} aria-expanded={showBuild}>
          {showBuild ? "−" : "+"} {t("dashboard.buildTitle")}
        </Button>
      }
    >
      {showBuild && (
        <div className="mb-4 rounded-lg bg-paper p-3">
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {view.build_options.map((option) => (
              <OptionCard key={option.kind} option={option} view={view} act={act} />
            ))}
          </div>
          <p className="mt-3 text-xs text-muted">
            {t("dashboard.buildHint", { count: view.rules.max_constructions })}
          </p>
        </div>
      )}
      <ul className="divide-y divide-rule/70">
        {view.buildings.map((b) => (
          <BuildingRow key={b.id} b={b} view={view} act={act} />
        ))}
      </ul>
    </Card>
  );
}
