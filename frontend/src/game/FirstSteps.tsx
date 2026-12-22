import { CheckCircle2, Circle, GraduationCap } from "lucide-react";
import { useState } from "react";
import { Button, Card, cx } from "../components/ui";
import { useI18n } from "../i18n";
import type { RoundView } from "./types";

export type StepTab = "plant" | "market" | "contracts" | "company";

type Step = { key: string; tab: StepTab; done: boolean };

const total = (counts: Record<string, number>, prefix: string) =>
  Object.entries(counts).reduce((sum, [item, n]) => (item.startsWith(prefix) ? sum + n : sum), 0);

/** The first moves of an archetype, checked off by what the company has done. */
export function firstSteps(view: RoundView): Step[] {
  const { sold, produced } = view.progress;
  const has = (kind: string) =>
    view.buildings.some((b) => b.kind === kind) || view.build_queue.some((b) => b.kind === kind);
  const stock = (prefix: string) =>
    view.market.some((m) => m.item.startsWith(prefix) && m.stock > 0) ||
    view.orders.some((o) => o.side === "buy" && o.item.startsWith(prefix));
  const installed = view.buildings.some((b) =>
    Object.values(b.installed ?? {}).some((amount) => amount > 0),
  );
  const contract: Step = {
    key: "contract",
    tab: "contracts",
    done: view.contracts.length > 0 || view.offers.some((o) => o.from === view.company.id),
  };
  const release: Step = { key: "release", tab: "company", done: view.company.release_day > 0 };
  const expand: Step = { key: "expand", tab: "plant", done: view.progress.invested > 0 };

  switch (view.company.archetype) {
    case "fab_startup":
      return [
        { key: "sellWafers", tab: "market", done: total(sold, "") > 0 },
        { key: "testLab", tab: "plant", done: has("test_lab") },
        { key: "sellChips", tab: "market", done: total(sold, "chip:") > 0 },
        contract,
        release,
      ];
    case "module_assembler":
      return [
        {
          key: "buyChips",
          tab: "market",
          done: stock("chip:") || total(produced, "module:") > 0,
        },
        { key: "sellModules", tab: "market", done: total(sold, "module:") > 0 },
        contract,
        expand,
        release,
      ];
    case "data_center":
      return [
        {
          key: "buyModules",
          tab: "market",
          done: stock("module:") || installed || total(produced, "compute") > 0,
        },
        { key: "install", tab: "plant", done: installed || total(produced, "compute") > 0 },
        { key: "sellCompute", tab: "contracts", done: total(sold, "compute") > 0 },
        contract,
        release,
      ];
    default:
      return [
        { key: "buyGoods", tab: "market", done: stock("") || total(sold, "") > 0 },
        { key: "sellGoods", tab: "market", done: total(sold, "") > 0 },
        contract,
        expand,
        release,
      ];
  }
}

const hiddenKey = (round: number) => `bf-first-steps-hidden-${round}`;

export function FirstSteps({ view, go }: { view: RoundView; go: (tab: StepTab) => void }) {
  const { t, label } = useI18n();
  const [hidden, setHidden] = useState(
    () => localStorage.getItem(hiddenKey(view.round.id)) !== null,
  );
  const steps = firstSteps(view);
  const next = steps.find((s) => !s.done);
  if (hidden || !next || view.round.status === "finished") return null;
  return (
    <Card
      title={t("firstSteps.title")}
      icon={<GraduationCap className="size-4" />}
      actions={
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            localStorage.setItem(hiddenKey(view.round.id), "1");
            setHidden(true);
          }}
        >
          {t("firstSteps.hide")}
        </Button>
      }
      className="border-accent/40"
    >
      <p className="mb-3 text-sm text-muted">{t("firstSteps.intro")}</p>
      <ol className="space-y-2.5 text-sm">
        {steps.map((s) => (
          <li key={s.key} className="flex gap-2.5">
            {s.done ? (
              <CheckCircle2
                className="mt-0.5 size-4 shrink-0 text-good"
                aria-label={t("firstSteps.done")}
              />
            ) : (
              <Circle
                className={cx("mt-0.5 size-4 shrink-0", s === next ? "text-accent" : "text-rule")}
                aria-hidden
              />
            )}
            <div className="min-w-0">
              <p className={cx(s === next ? "font-semibold" : "text-muted")}>
                {label(`firstSteps.steps.${s.key}.title`)}
              </p>
              {s === next && (
                <>
                  <p className="mt-0.5 text-muted">{label(`firstSteps.steps.${s.key}.text`)}</p>
                  <Button size="sm" className="mt-2" onClick={() => go(s.tab)}>
                    {t("firstSteps.go", { tab: label(`dashboard.tabs.${s.tab}`) })}
                  </Button>
                </>
              )}
            </div>
          </li>
        ))}
      </ol>
    </Card>
  );
}
